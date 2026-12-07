package daemon

import "os/exec"

// send shows a notification with notify-send and waits for it. The "--" stops a title or
// body that starts with "-" from being read as a flag.
func send(title, body string) error {
	return exec.Command("notify-send", "--", title, body).Run()
}
