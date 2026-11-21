package update

import (
	"context"
	"time"

	"github.com/secondshift-labs/gadfly/internal/settings"
)

// Notice returns the line that says that a newer release exists, or no text. It looks at most once in the
// hours that the setting update.noticeHours gives, and records the look whether or not it worked, so that a
// machine with no network does not wait at every command. It is silent on every failure, and it gives up
// after the seconds that update.noticeSeconds gives.
func Notice(ctx context.Context, e Env) string {
	if !isRelease(e.Version) {
		return ""
	}
	s, err := settings.Load(e.Settings)
	if err != nil {
		return ""
	}
	if on, err := s.Bool("update.notice"); err != nil || !on {
		return ""
	}
	hours, err := s.Int("update.noticeHours")
	if err != nil {
		return ""
	}
	seconds, err := s.Int("update.noticeSeconds")
	if err != nil {
		return ""
	}
	pin, err := s.Text("update.version")
	if err != nil || pin != "" {
		// A machine that is held at one release is not told about another.
		return ""
	}
	st, err := ReadState(e.Settings)
	if err != nil {
		return ""
	}
	if last, err := time.Parse(time.RFC3339, st.CheckedAt); err == nil && e.now().Sub(last) < time.Duration(hours)*time.Hour {
		return ""
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	tag, lookErr := e.gh().Release(ctx, Repo, "")
	st.CheckedAt = e.now().UTC().Format(time.RFC3339)
	if lookErr == nil {
		st.Latest = tag
	}
	if err := WriteState(e.Settings, st); err != nil || lookErr != nil {
		return ""
	}
	if st.bad(tag) || !newer(versionOf(tag), e.Version) {
		return ""
	}
	return "gadfly " + versionOf(tag) + " is out, and this is " + e.Version + "; run `gadfly update`"
}
