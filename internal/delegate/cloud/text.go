package cloud

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/shakestzd/wipnote/core/hostpath"
	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
)

// ErrText refuses a brief or message that may not go to the cloud.
var ErrText = errors.New("cloud: this text is not sent")

var itemID = regexp.MustCompile(`(?i)\b(?:feat|bug|spk|trk)-[a-z0-9]{6,}\b`)

// attachPattern is a text that --cloud reads as an existing session.
var attachPattern = regexp.MustCompile(cloudgate.CloudSession + `\S*$`)

// CheckText refuses text that holds a credential or a path in a home folder. It
// names the line and never the value. It also refuses text that claude would
// not read as text: an option, or a session to attach to.
func CheckText(text string) error {
	trimmed := strings.TrimSpace(text)
	switch {
	case trimmed == "":
		return fmt.Errorf("%w: it is empty", ErrText)
	case strings.HasPrefix(text, "-"):
		return fmt.Errorf("%w: it starts with -, which claude reads as an option. Start with a word", ErrText)
	case attachPattern.MatchString(trimmed):
		return fmt.Errorf("%w: it is only a session id or a link, which claude opens as an existing session", ErrText)
	}
	if n := secretLine(text); n > 0 {
		return fmt.Errorf("%w: line %d looks like it holds a credential", ErrText, n)
	}
	for i, line := range strings.Split(text, "\n") {
		if itemID.MatchString(line) {
			return fmt.Errorf("%w: line %d holds a work item id", ErrText, i+1)
		}
		if hostpath.Check("line", line) != nil { // its error shows the path
			return fmt.Errorf("%w: line %d holds a path in a home folder, which the cloud does not have. Use a path in the project", ErrText, i+1)
		}
	}
	return nil
}

// secretLine is the number of the line where the first credential ends, or 0.
// A credential can span two lines, so it looks for the shortest run of leading
// lines that matches and not at each line alone.
func secretLine(text string) int {
	if !secretscan.Match([]byte(text)) {
		return 0
	}
	lines := strings.SplitAfter(text, "\n")
	return 1 + sort.Search(len(lines)-1, func(i int) bool {
		return secretscan.Match([]byte(strings.Join(lines[:i+1], "")))
	})
}
