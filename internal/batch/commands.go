package batch

import "github.com/secondshift-labs/gadfly/internal/settings"

// The review commands. It is a port of the batch script's commands.js. The two values there are the built-in
// values of two settings here, and a test holds each pair equal.

// defaultReviewCmd is the command that a review agent is started with when nothing names another. It is the
// built-in value of the setting batch.reviewCommand.
const defaultReviewCmd = "/gadfly:gadfly-review-pr"

// defaultLoupeReviewCmds holds the review commands that write loupe runs, when nothing names others: the
// skill under the plugin's name, and under its bare name. It is the built-in value of the setting
// batch.loupeCommands.
var defaultLoupeReviewCmds = []string{"/gadfly:gadfly-review-pr", "/gadfly-review-pr"}

// loupeReviewCmds returns the review commands that write loupe runs. Loupe on PATH is not enough to tell: a
// review that never touches loupe leaves the skip checks and the wait with nothing to find.
//
// The script fixed the list when it loaded, from REVIEW_BATCH_LOUPE_CMDS or else from the default. The setting
// batch.loupeCommands gives it here, and that variable is the setting's first source. The variable replaces the
// list and does not add to it, so that a copy of the skill that ships the list empty can opt in. An empty
// variable is therefore an empty list, and not a variable that is not set.
func loupeReviewCmds(s *settings.Settings) ([]string, error) {
	cmds, _, err := s.List("batch.loupeCommands")
	return cmds, err
}
