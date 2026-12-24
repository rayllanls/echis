package server

import (
	"time"

	"github.com/rayllanls/echis/agent"
	"github.com/rayllanls/echis/db"
)

// Server-side resolution of the retry policy. Of the five layers:
//   - connection / empty response / same-provider safe window belong to the endpoint: each LLM profile
//     can override the global default (an empty item inherits the global one, and without that the
//     built-in default);
//   - breaker / intent rerun belong to the process and only exist globally.
//
// The global policy costs one settings row per read, and every caller is on a low-frequency path
// (building a provider, ending a work, saving a profile), so no cache is worth it. The breaker
// parameters are the exception: they are read on every failure, so applyRetryPolicy pushes them to the
// Registry.

// retryPolicy reads the global policy; a nil DB yields the zero policy (all
// layers on their built-in defaults).
func (s *Server) retryPolicy() db.LLMRetryPolicy {
	if s.m == nil || s.m.pg == nil {
		return db.LLMRetryPolicy{}
	}
	return s.m.pg.LLMRetryPolicy()
}

// resolveRetry layers one profile's override on top of the global policy and
// converts the result into the form agent.Config carries. Rules combine field by
// field, so a profile that only pins an interval still inherits the global count.
func resolveRetry(o db.RetryOverride, pol db.LLMRetryPolicy) agent.RetryConfig {
	connect := o.Connect.Or(pol.Connect)
	empty := o.Empty.Or(pol.Empty)
	stream := o.Stream.Or(pol.Stream)
	return agent.RetryConfig{
		// Attempts keep the raw meaning "0 = default / negative = off" here: the SDK's MaxRetries /
		// EmptyResponseRetries work exactly the same, so it can resolve them itself.
		ConnectAttempts: connect.Attempts, ConnectInterval: connect.Interval(),
		EmptyAttempts: empty.Attempts, EmptyInterval: empty.Interval(),
		StreamAttempts: stream.Attempts, StreamInterval: stream.Interval(),
	}
}

// applyProfileRetry fills cfg.Retry for a profile read from the DB.
func (s *Server) applyProfileRetry(cfg *agent.Config, p *db.LLMProfile) {
	if p == nil {
		return
	}
	cfg.Retry = resolveRetry(p.Retry, s.retryPolicy())
}

// Defaults of the breaker (failover cooldown), the same as those built into llmpool; they are only
// overridden when the user configured a value.
// For the intent rerun defaults see modelErrorRetries / modelErrorRetryBackoff in engine.go.

// applyRetryPolicy pushes the process-wide layers of the policy into the objects
// that consume them on a hot path: the circuit-breaker registry. Called at
// startup and whenever the policy is saved.
func (s *Server) applyRetryPolicy() {
	pol := s.retryPolicy()
	if s.llmHealth != nil {
		s.llmHealth.SetPolicy(pol.Breaker.Attempts, pol.Breaker.Interval())
	}
}

// modelErrorRetryPolicy resolves the intent-level replay knobs (layer ⑤): how
// many times a model_error work is re-run and how long to back off between runs.
func (e *Engine) modelErrorRetryPolicy() (retries int, backoff time.Duration) {
	retries, backoff = modelErrorRetries, modelErrorRetryBackoff
	if e == nil || e.m == nil || e.m.pg == nil {
		return retries, backoff
	}
	rule := e.m.pg.LLMRetryPolicy().Intent
	if rule.Attempts != 0 {
		retries = max(rule.Attempts, 0)
	}
	if d := rule.Interval(); d > 0 {
		backoff = d
	}
	return retries, backoff
}

// emptyTurnNudgeLimit resolves how many empty-turn continuations one work may
// inject (see steerHooks.Stop). It deliberately reuses layer 2's knob, "empty response retries": they
// are two ways of doing the same thing. The SDK layer covers "no content block at all" by resending
// the same request; this one covers "thinking only, no text and no tool" by appending an instruction
// so the model continues from its thinking (resending is pointless for an empty turn caused by the
// shape of the context). They define "empty" differently because the SDK checks whether any event was
// yielded and a thinking delta is an event, but a user who sets "empty response retries" means "try
// again when the model produced nothing useful", so one number for both matches that expectation.
//
// It reads the global policy and not a profile override: a run may switch profile through failover,
// and this is the total for the whole intent, which should not change with the endpoint. Same meaning
// as the SDK's emptyRetries(): 0 = default defaultEmptyTurnNudges; negative = off; >0 = that value.
func (e *Engine) emptyTurnNudgeLimit() int {
	if e == nil || e.m == nil || e.m.pg == nil {
		return defaultEmptyTurnNudges
	}
	switch n := e.m.pg.LLMRetryPolicy().Empty.Attempts; {
	case n == 0:
		return defaultEmptyTurnNudges
	case n < 0:
		return 0
	default:
		return n
	}
}
