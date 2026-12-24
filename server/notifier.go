package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/rayllanls/echis/db"
	"github.com/rayllanls/echis/notify"
)

// Global settings keys (stored in the settings key-value table, no table needed).
const (
	// settingNotifyEnabled is the main push switch. On by default: it is a quick stop during
	// maintenance, not what enables the feature; that is whether any channel is configured.
	settingNotifyEnabled = "notify_enabled"
	// settingNotifyPublicBaseURL is the external address used to link back to a finding (e.g.
	// https://echis.example.com). Empty = messages have no link button.
	// The project had no external address setting to reuse, hence this one.
	settingNotifyPublicBaseURL = "notify_public_base_url"
	// settingNotifyDigestMinutes is the digest period (minutes).
	settingNotifyDigestMinutes = "notify_digest_interval_min"
)

const (
	// notifyTick is the polling interval of the delivery engine. 3 seconds is the best real-time
	// behavior it can offer and the main delay between "finding stored" and "message in the IM".
	notifyTick = 3 * time.Second
	// notifyLease is the lease given when claiming a delivery. It must be clearly longer than the
	// worst case of one delivery (HTTP client timeout of the notify package: 15s), otherwise two
	// dispatchers could deliver the same row.
	notifyLease = 3 * time.Minute
	// notifyFanOutPerTick limits how many events are dispatched per round, so enabling the first
	// channel does not expand the whole backlog at once.
	notifyFanOutPerTick = 200
	// notifyDefaultDigestMinutes is the default digest period.
	notifyDefaultDigestMinutes = 30
	// notifyUnlimitedBurstPerTick is the per-round limit of a channel without a rate limit.
	// It keeps "one unlimited channel + one scan with a thousand findings" from blocking a round for a
	// long time.
	notifyUnlimitedBurstPerTick = 50
	// notifyMaxSendsPerChannelPerTick is how many deliveries one channel sends per round at most.
	//
	// It follows from the **lease**: rows are claimed with a lease (notifyLease = 3 minutes), and if
	// the worst case of the serial deliveries in one round exceeds it, the lease of the last ones
	// expires before they are sent. Within one process that does not matter (Run is a single goroutine
	// and ticks do not overlap), but with **two processes on the same database** the other one would
	// claim the expired rows and send them again, count attempts twice and mark them failed while the
	// first is still delivering.
	//
	// Value: 3-minute lease / 30s per-send timeout = 6 uses the lease **exactly**, with no margin, so
	// it cannot be used; 5 makes the worst case 150s and leaves 30s.
	// TestNotifyTickBudgetFitsWithinLease pins this relation: changing notifyLease, notifySendTimeout
	// or this value breaks that assertion.
	notifyMaxSendsPerChannelPerTick = 5
	// notifySendTimeout is the timeout of one delivery. It also determines the constant above: their
	// product must not exceed notifyLease, see TestNotifyTickBudgetFitsWithinLease.
	notifySendTimeout = 30 * time.Second
)

// notifyBackoff is the backoff sequence of failed deliveries, indexed by attempts made.
// 3 attempts (including the first) match db.MaxNotifyAttempts; change both together.
var notifyBackoff = []time.Duration{
	time.Second,
	5 * time.Second,
	30 * time.Second,
}

// Notifier is the delivery engine of the finding notifications.
//
// It runs beside Scheduler in its own goroutine (see server.New). It deliberately does not share
// Scheduler's tick: push needs real-time behavior (3s) that triggers do not, and a failure in one must
// not affect the other.
type Notifier struct {
	s  *Server
	pg *db.DB

	// mu protects buckets. There are few channels and little contention, so one mutex is enough.
	mu      sync.Mutex
	buckets map[int64]*notifyBucket
}

// notifyBucket is the token bucket of one channel.
//
// A token bucket is used instead of "count per minute and reset" because the latter behaves badly at
// the edges: 20 messages at the end of one window and 20 at the start of the next are 40 within a
// second to the platform, which throttles them. A bucket refills at a constant rate and avoids such
// bursts.
type notifyBucket struct {
	tokens   float64
	lastFill time.Time
}

func newNotifier(s *Server) *Notifier {
	return &Notifier{s: s, pg: s.m.pg, buckets: map[int64]*notifyBucket{}}
}

// Run loops until ctx ends. server.New starts it once.
func (n *Notifier) Run(ctx context.Context) {
	if n.pg == nil {
		return
	}
	t := time.NewTicker(notifyTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.step(ctx)
		}
	}
}

// step runs one round: dispatch new events, then deliver what is due.
//
// A failure at any step is only logged and does not stop the loop: a notification failure must never
// become a process-level problem. Every tick is independent, so the next one retries.
func (n *Notifier) step(ctx context.Context) {
	if !n.enabled() {
		return
	}
	if _, _, err := n.pg.FanOutPendingEvents(ctx, notifyFanOutPerTick); err != nil {
		log.Printf("[notify] could not dispatch the events: %v", err)
		return
	}
	channels, err := n.pg.ListNotificationChannels(ctx)
	if err != nil {
		log.Printf("[notify] could not read the channels: %v", err)
		return
	}
	baseURL := n.publicBaseURL()
	for _, ch := range channels {
		if !ch.IsEnabled() {
			continue
		}
		// The bucket counts **messages** (i.e. HTTP requests), not findings. In realtime mode they are
		// the same (one message per finding); in digest mode a whole batch becomes one message and
		// uses one token.
		//
		// Both modes ask the bucket first and then claim that many. The order matters: otherwise
		// deliveries held back by the limiter would already have used up retries.
		now := time.Now()
		if ch.Mode == db.NotifyModeDigest {
			tokens, claimLimit := digestTickPlan()
			if n.takeTokens(ch.ID, ch.RatePerMin, tokens, now) <= 0 {
				continue
			}
			n.stepDigest(ctx, ch, claimLimit, baseURL)
			continue
		}
		allow := n.takeTokens(ch.ID, ch.RatePerMin, notifyMaxSendsPerChannelPerTick, now)
		if allow <= 0 {
			continue
		}
		n.stepRealtime(ctx, ch, allow, baseURL)
	}
}

// digestTickPlan returns the token cost of a digest channel in this round and the upper bound of the
// batch size.
//
// The two results are **different units**, which is why this is its own function:
//
//   - tokens counts messages. One batch is one message and one HTTP request, so it is always 1.
//     rate_per_min therefore still applies to digests (at most that many digest messages per minute).
//   - claimLimit is how many findings one batch may hold. Only the memory bound applies; it has
//     nothing to do with the request budget.
//
// Passing the per-round request budget (notifyMaxSendsPerChannelPerTick, derived from the lease) as
// the batch size would give a rate_per_min=20 channel one token per 3-second tick and one finding per
// digest message: realtime push with digest wording, a series of "1 new finding in the last 30
// minutes", and db.MaxDigestBatchSize never reached.
//
// End-to-end tests do not show that easily (they pass a large limit to stepDigest and skip the
// allowance computed in step), so the decision lives here and
// TestDigestTickPlanDecouplesBatchSizeFromSendBudget pins it.
func digestTickPlan() (tokens, claimLimit int) {
	return 1, db.MaxDigestBatchSize
}

// stepRealtime claims and delivers a channel's realtime tasks, one message per finding.
func (n *Notifier) stepRealtime(ctx context.Context, ch *db.NotificationChannel, allow int, baseURL string) {
	deliveries, err := n.pg.ClaimRealtimeDeliveries(ctx, ch.ID, allow, notifyLease)
	if err != nil {
		log.Printf("[notify] could not take realtime deliveries channel=%d: %v", ch.ID, err)
		return
	}
	if len(deliveries) == 0 {
		return
	}
	channel, cfg, ok := n.adapt(ch)
	if !ok {
		_ = n.pg.FailDeliveries(ctx, deliveryIDs(deliveries), fmt.Sprintf("Channel type %q is not registered", ch.Kind))
		return
	}
	for _, dl := range deliveries {
		msg, err := n.renderSingle(ctx, dl, baseURL)
		if err != nil {
			// A render failure is a problem in the local data; a retry will not fix it.
			_ = n.pg.FailDeliveries(ctx, []int64{dl.ID}, err.Error())
			continue
		}
		n.send(ctx, channel, cfg, msg, []*db.NotificationDelivery{dl})
	}
}

// stepDigest merges a channel's pending deliveries into one message when the batch is due.
func (n *Notifier) stepDigest(ctx context.Context, ch *db.NotificationChannel, allow int, baseURL string) {
	window := n.digestInterval()
	due, err := n.pg.DigestBatchDue(ctx, ch.ID, window)
	if err != nil {
		log.Printf("[notify] could not check the digest batch channel=%d: %v", ch.ID, err)
		return
	}
	if !due {
		return
	}
	deliveries, err := n.pg.ClaimDigestBatch(ctx, ch.ID, allow, notifyLease)
	if err != nil {
		log.Printf("[notify] could not take the digest batch channel=%d: %v", ch.ID, err)
		return
	}
	if len(deliveries) == 0 {
		return
	}
	channel, cfg, ok := n.adapt(ch)
	if !ok {
		_ = n.pg.FailDeliveries(ctx, deliveryIDs(deliveries), fmt.Sprintf("Channel type %q is not registered", ch.Kind))
		return
	}
	msg, included, err := n.renderBatch(ctx, deliveries, baseURL, int(window.Minutes()))
	if err != nil {
		_ = n.pg.FailDeliveries(ctx, deliveryIDs(deliveries), err.Error())
		return
	}
	// Deliveries with a broken snapshot, which did not make it into the message, must be failed
	// explicitly. Otherwise they would be outside included, neither in the message nor among the
	// failures: the bulk marking after a successful send would miss them and they would stay in
	// sending, claimed again after every lease.
	if skipped := excludeDeliveries(deliveries, included); len(skipped) > 0 {
		reason := "The saved event could not be read, so this finding has no message"
		if fErr := n.pg.FailDeliveries(ctx, deliveryIDs(skipped), reason); fErr != nil {
			log.Printf("[notify] could not mark unreadable deliveries channel=%s ids=%v: %v", ch.Kind, deliveryIDs(skipped), fErr)
		}
		log.Printf("[notify] skipped %d unreadable deliveries channel=%d", len(skipped), ch.ID)
	}
	// Pass only those that made it into the message to send: included[i] matches msg.Items[i] exactly,
	// and send relies on that to map "the channel fitted the first K" to the right delivery rows.
	n.send(ctx, channel, cfg, msg, included)
}

// send delivers and moves the state according to the result.
//
// All deliveries of a batch (possibly dozens in digest mode) share one result: delivered, or the whole
// batch is retried. There is no per-item retry, since a digest is one message and resending part of it
// would break the meaning of the batch.
//
// The one exception is **splitting by the channel's length limit**: when the channel reports that only
// the first K fitted, those from K+1 on must wait for the next batch instead of being marked delivered
// too. Otherwise the findings cut off would be neither in the message nor among the failures: gone.
func (n *Notifier) send(ctx context.Context, channel notify.Channel, cfg map[string]any, msg notify.Message, deliveries []*db.NotificationDelivery) {
	// Limit each delivery so one stuck channel does not hold up the rest of the round.
	sendCtx, cancel := context.WithTimeout(ctx, notifySendTimeout)
	defer cancel()
	delivered, err := channel.Send(sendCtx, cfg, msg)
	if err == nil && delivered > 0 {
		if delivered > len(deliveries) {
			// The channel cannot have delivered more than we sent. If it says so, the render layer
			// miscounted: treat all as delivered and log it, which is better than corrupting the
			// records.
			log.Printf("[notify] the channel reported %d delivered, more than the %d sent channel=%s; treating all as delivered",
				delivered, len(deliveries), channel.Kind())
			delivered = len(deliveries)
		}
		sent, rest := deliveries[:delivered], deliveries[delivered:]
		if err := n.pg.MarkDeliveriesSent(ctx, deliveryIDs(sent)); err != nil {
			log.Printf("[notify] could not mark as delivered channel=%s ids=%v: %v", channel.Kind(), deliveryIDs(sent), err)
		}
		if len(rest) > 0 {
			// This message reached the channel's length limit: put the rest back in the queue right
			// away for the next tick.
			// DeferDeliveries and not RescheduleDeliveries: this is not a failure and must not consume
			// the retry budget (the claim already counted +1, which is undone there).
			if err := n.pg.DeferDeliveries(ctx, deliveryIDs(rest),
				fmt.Sprintf("The message reached the channel size limit; only the first %d were sent and the rest go in the next batch", delivered)); err != nil {
				log.Printf("[notify] could not queue the next part channel=%s ids=%v: %v", channel.Kind(), deliveryIDs(rest), err)
			}
		}
		return
	}
	if err == nil {
		// The channel reported neither an error nor how many were delivered. Treat it as a failure
		// (with backoff), so the delivery is not claimed forever without ever being marked.
		err = fmt.Errorf("The channel did not report how many were delivered (delivered=%d)", delivered)
	}

	// Failures are decided **per delivery**, not by the maximum attempts in the batch.
	//
	// Failing the whole batch on `maxAttempts(deliveries) >= MaxNotifyAttempts` would let one old
	// delivery (attempts=2) drag new ones in the same batch (attempts=1) into failed: new findings
	// lost for good without a single retry.
	permanent := notify.IsPermanent(err)
	var failIDs, exhaustedIDs []int64
	byDelay := map[time.Duration][]int64{}
	for _, dl := range deliveries {
		switch {
		case permanent:
			failIDs = append(failIDs, dl.ID)
		case dl.Attempts >= db.MaxNotifyAttempts:
			exhaustedIDs = append(exhaustedIDs, dl.ID)
		default:
			delay := notifyBackoff[min(dl.Attempts, len(notifyBackoff)-1)]
			byDelay[delay] = append(byDelay[delay], dl.ID)
		}
	}

	if len(failIDs) > 0 {
		if fErr := n.pg.FailDeliveries(ctx, failIDs, err.Error()); fErr != nil {
			log.Printf("[notify] could not mark as failed channel=%s ids=%v: %v", channel.Kind(), failIDs, fErr)
		}
	}
	if len(exhaustedIDs) > 0 {
		reason := fmt.Sprintf("Failed after %d retries: %s", db.MaxNotifyAttempts, err)
		if fErr := n.pg.FailDeliveries(ctx, exhaustedIDs, reason); fErr != nil {
			log.Printf("[notify] could not mark as failed channel=%s ids=%v: %v", channel.Kind(), exhaustedIDs, fErr)
		}
	}
	// Reschedule grouped by delay: there are only 3 backoff steps, so there are few groups and no need
	// for one UPDATE per row (500 round trips for a batch of 500).
	for delay, group := range byDelay {
		if rErr := n.pg.RescheduleDeliveries(ctx, group, delay, err.Error()); rErr != nil {
			log.Printf("[notify] could not schedule the delivery again channel=%s ids=%v: %v", channel.Kind(), group, rErr)
		}
	}
	if len(failIDs)+len(exhaustedIDs) > 0 {
		log.Printf("[notify] delivery failed channel=%d kind=%s permanent=%d out of retries=%d to retry=%d: %s",
			deliveries[0].ChannelID, channel.Kind(), len(failIDs), len(exhaustedIDs), len(byDelay), err)
	}
}

// excludeDeliveries returns those in all that are not in keep (compared by pointer).
// It finds the deliveries that did not make it into the message; they must be handled explicitly.
func excludeDeliveries(all, keep []*db.NotificationDelivery) []*db.NotificationDelivery {
	inKeep := make(map[*db.NotificationDelivery]bool, len(keep))
	for _, dl := range keep {
		inKeep[dl] = true
	}
	var out []*db.NotificationDelivery
	for _, dl := range all {
		if !inKeep[dl] {
			out = append(out, dl)
		}
	}
	return out
}

// adapt gets the channel implementation and parses its config.
// ok=false means the kind is not registered; the delivery must fail instead of being retried forever.
func (n *Notifier) adapt(ch *db.NotificationChannel) (notify.Channel, map[string]any, bool) {
	channel, ok := notify.Get(ch.Kind)
	if !ok {
		return nil, nil, false
	}
	var cfg map[string]any
	if len(ch.Config) > 0 {
		// On a parse failure use an empty map: the channel's own Validate reports which field is
		// missing, which helps the user more than a JSON error.
		_ = json.Unmarshal(ch.Config, &cfg)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	return channel, cfg, true
}

// renderSingle renders the message of one finding.
func (n *Notifier) renderSingle(ctx context.Context, dl *db.NotificationDelivery, baseURL string) (notify.Message, error) {
	snap, err := parseSnapshot(dl)
	if err != nil {
		return notify.Message{}, err
	}
	item, err := n.itemFor(ctx, snap, baseURL)
	if err != nil {
		return notify.Message{}, err
	}
	return notify.Message{Items: []notify.Item{item}, HomeURL: baseURL}, nil
}

// renderBatch renders a digest message. Snapshots are parsed one by one: a broken one is skipped
// without losing the whole digest.
//
// included and msg.Items correspond **strictly one to one** (delivery i ↔ item i). This is a hard
// requirement: the caller marks the first K deliveries as delivered from "the channel fitted the first
// K". Skipping a broken snapshot without removing its delivery from included would shift the indexes:
// the broken one would be marked delivered and a good one judged undelivered.
// The caller fails the broken ones explicitly, see stepDigest.
func (n *Notifier) renderBatch(ctx context.Context, deliveries []*db.NotificationDelivery, baseURL string, windowMinutes int) (notify.Message, []*db.NotificationDelivery, error) {
	items := make([]notify.Item, 0, len(deliveries))
	included := make([]*db.NotificationDelivery, 0, len(deliveries))
	for _, dl := range deliveries {
		snap, err := parseSnapshot(dl)
		if err != nil {
			// A broken snapshot goes neither into the message nor into included; the caller handles it
			// (failing it explicitly instead of letting it pass as delivered).
			log.Printf("[notify] unreadable item skipped in the digest delivery=%d: %v", dl.ID, err)
			continue
		}
		item, err := n.itemFor(ctx, snap, baseURL)
		if err != nil {
			return notify.Message{}, nil, err
		}
		items = append(items, item)
		included = append(included, dl)
	}
	if len(items) == 0 {
		return notify.Message{}, nil, fmt.Errorf("None of the %d deliveries in the batch could be read", len(deliveries))
	}
	return notify.Message{
		Items:         items,
		Batch:         true,
		WindowMinutes: windowMinutes,
		HomeURL:       baseURL,
	}, included, nil
}

// itemFor renders an event snapshot into an item to push, resolving asset names and the link to the
// details.
func (n *Notifier) itemFor(ctx context.Context, snap notify.Snapshot, baseURL string) (notify.Item, error) {
	assets, err := n.pg.NotificationAssetNames(ctx, snap.AssetIDs)
	if err != nil {
		// Failing to resolve asset names must not stop the push: a missing line of assets is far
		// better than a missing notification.
		log.Printf("[notify] could not read the asset names finding=%d: %v", snap.FindingID, err)
	}
	item := notify.Item{
		FindingID:  snap.FindingID,
		Name:       snap.Name,
		VulnClass:  snap.VulnClass,
		Severity:   snap.Severity,
		Summary:    snap.Summary,
		Assets:     assets,
		FromStatus: snap.FromStatus,
		ToStatus:   snap.ToStatus,
	}
	if baseURL != "" {
		// For the details route see web/src/app/(main)/function/findings/detail/page.tsx, which reads
		// the finding id from the id query parameter.
		item.DetailURL = fmt.Sprintf("%s/function/findings/detail?id=%d", baseURL, snap.FindingID)
	}
	return item, nil
}

// takeTokens takes **at most want** tokens from the channel's bucket and returns how many it got.
//
// One token = one message (one HTTP request). In realtime mode the caller asks for as many as it
// needs; in digest mode a whole batch is one message, so it asks for 1.
//
// The capacity is the channel's per-minute limit, refilled at a constant rate. ratePerMin<=0 means
// unlimited and returns a finite but large value, so a round is not held up by an endless backlog.
//
// want is necessary: without it the bucket would be emptied every time, and as the caller has its own
// per-round limit, the extra tokens would be lost before the next refill. The accumulated burst would
// never be usable, and even a round with nothing to send would be charged.
func (n *Notifier) takeTokens(channelID int64, ratePerMin, want int, now time.Time) int {
	if want <= 0 {
		return 0
	}
	if ratePerMin <= 0 {
		return min(want, notifyUnlimitedBurstPerTick)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	b := n.buckets[channelID]
	if b == nil {
		b = &notifyBucket{tokens: float64(ratePerMin), lastFill: now}
		n.buckets[channelID] = b
	}
	// Refill by real elapsed time, at ratePerMin/60 per second.
	if elapsed := now.Sub(b.lastFill).Seconds(); elapsed > 0 {
		b.tokens = minF(float64(ratePerMin), b.tokens+elapsed*float64(ratePerMin)/60)
		b.lastFill = now
	}
	// Add a tiny epsilon before rounding down: tokens accumulate in floating point, and 0.5 + 0.5 may
	// give 0.9999999999, which int() would cut to 0, a full bucket that yields no token. 1e-9 is far
	// less than a token and hides no real deficit.
	take := min(int(b.tokens+1e-9), want)
	if take <= 0 {
		return 0
	}
	b.tokens -= float64(take)
	return take
}

// enabled reads the main switch.
func (n *Notifier) enabled() bool {
	return n.pg.GetBool(settingNotifyEnabled, true)
}

// publicBaseURL returns the external address for links, without the trailing slash.
func (n *Notifier) publicBaseURL() string {
	v, ok, err := n.pg.GetSetting(settingNotifyPublicBaseURL)
	if err != nil || !ok {
		return ""
	}
	return trimTrailingSlash(v)
}

// digestInterval returns the digest period, falling back to the default when invalid or not
// configured.
func (n *Notifier) digestInterval() time.Duration {
	v, ok, err := n.pg.GetSetting(settingNotifyDigestMinutes)
	if err != nil || !ok {
		return time.Duration(notifyDefaultDigestMinutes) * time.Minute
	}
	m := 0
	if _, err := fmt.Sscanf(v, "%d", &m); err != nil || m <= 0 {
		return time.Duration(notifyDefaultDigestMinutes) * time.Minute
	}
	return time.Duration(m) * time.Minute
}

// parseSnapshot parses the snapshot of the delivery's event.
func parseSnapshot(dl *db.NotificationDelivery) (notify.Snapshot, error) {
	var snap notify.Snapshot
	if len(dl.Snapshot) == 0 {
		return snap, fmt.Errorf("The saved event of delivery %d is empty", dl.ID)
	}
	if err := json.Unmarshal(dl.Snapshot, &snap); err != nil {
		return snap, fmt.Errorf("Could not read the saved event of delivery %d: %w", dl.ID, err)
	}
	if snap.Kind == "" {
		// The kind in the event row wins; the copy in the snapshot may come from an old version.
		snap.Kind = dl.EventKind
	}
	return snap, nil
}

func deliveryIDs(deliveries []*db.NotificationDelivery) []int64 {
	out := make([]int64, 0, len(deliveries))
	for _, dl := range deliveries {
		out = append(out, dl.ID)
	}
	return out
}

func trimTrailingSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
