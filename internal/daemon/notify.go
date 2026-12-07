package daemon

// Notify sends a desktop notification and waits for the command to finish. It has no
// deduplication; the watchdog calls it once and then exits.
func Notify(title, body string) error {
	return send(title, body)
}
