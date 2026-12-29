package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/linaking/loremd/v2/internal/connector"
)

// Approval is a person's permission for one command, file, local git, report or url source to run on this
// machine (ADR 0008). It lives in the user config, never in the wiki, so a
// teammate's push can't bring one along.
type Approval struct {
	Wiki         string `toml:"wiki"`
	Connector    string `toml:"connector"`
	TargetSHA256 string `toml:"target_sha256"`
	// Target is for people reading the config. It's never matched.
	Target   string    `toml:"target"`
	Approved time.Time `toml:"approved"`
}

// approvalHash covers the connector and the approval's scope: the target as the
// summary page has it, or for a url source its host.
func approvalHash(sourceKind, scope string) string {
	sum := sha256.Sum256([]byte(sourceKind + "\x00" + scope))
	return hex.EncodeToString(sum[:])
}

// UnapprovedError means a source can't run until a person approves it at a terminal.
type UnapprovedError struct{ Source *Source }

func (e *UnapprovedError) Error() string {
	return fmt.Sprintf("%s: this %s source isn't approved on this machine", e.Source.Name, e.Source.SourceKind)
}

// Approved reports whether s may run on this machine: it needs no
// approval, or a person approved its scope for this wiki.
func (w *Wiki) Approved(s *Source) (bool, error) {
	if !connector.NeedsApproval(s.SourceKind, s.Target) {
		return true, nil
	}
	scope, err := connector.ApprovalScope(s.SourceKind, s.Target)
	if err != nil {
		return false, err
	}
	uc, err := LoadUserConfig()
	if err != nil {
		return false, err
	}
	return w.Config.ID != "" && slices.ContainsFunc(uc.Approvals, func(a Approval) bool {
		return a.Wiki == w.Config.ID && a.Connector == s.SourceKind && a.TargetSHA256 == approvalHash(s.SourceKind, scope)
	}), nil
}

// Approve records that a person approved s's scope. Only call it with their answer
// from a terminal.
func (w *Wiki) Approve(s *Source, now time.Time) error {
	if w.Config.ID == "" {
		return fmt.Errorf("%s has no id, so an approval can't be tied to this wiki", ConfigFile)
	}
	scope, err := connector.ApprovalScope(s.SourceKind, s.Target)
	if err != nil {
		return err
	}
	uc, err := LoadUserConfig()
	if err != nil {
		return err
	}
	uc.Approvals = append(uc.Approvals, Approval{
		Wiki: w.Config.ID, Connector: s.SourceKind, TargetSHA256: approvalHash(s.SourceKind, scope),
		Target: scope, Approved: now.UTC().Truncate(time.Second),
	})
	return uc.Save()
}
