package wiki

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// StatedBy is the citation of a claim the user states today, naming them by git's
// user.name and user.email (architecture decision 19).
func (w *Wiki) StatedBy(today time.Time) (string, error) {
	// git config fails when the setting is missing, which leaves it empty here.
	name, _ := w.git("config", "user.name")
	email, _ := w.git("config", "user.email")
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	if name == "" || email == "" {
		return "", errors.New("a stated claim names you by git's user.name and user.email; set both with git config --global")
	}
	cite := fmt.Sprintf("Stated by %s <%s>, %s", name, email, today.Format(dateFormat))
	if !statedCiteRE.MatchString(cite) {
		return "", fmt.Errorf("git's user.name and user.email don't make a valid citation: %q", cite)
	}
	return cite, nil
}
