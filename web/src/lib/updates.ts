// Self-update is off in Echis: the server's release source still points to the
// upstream ARTEX project, so updating would replace Echis with ARTEX.
// Keep in sync with Enabled in selfupdate/github.go.
export const UPDATES_ENABLED: boolean = false;
