package daemon

import (
	"fmt"
	"os/exec"
)

// send shows a notification with osascript and waits for it.
func send(title, body string) error {
	script := fmt.Sprintf("display notification %q with title %q", body, title)
	return exec.Command("osascript", "-e", script).Run()
}
