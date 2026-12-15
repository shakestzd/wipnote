package materialize

import (
	"errors"
	"regexp"
	"strings"
)

const activityLogOpen = "<section data-activity-log>"

// activityEntryRe matches one activity-log entry: a <li> with data-event-id.
// Prompt rollup rows carry data-prompt-id instead, so they never match.
var activityEntryRe = regexp.MustCompile(`(?s)<li [^>]*\bdata-event-id="([^"]*)"[^>]*>.*?</li>`)

var errNoArticle = errors.New("no </article> marker")

// placeRollup removes any prior rollup section from content and inserts
// section just before the activity log, so the activity log stays the file's
// last list. The session appender adds each entry before the last </ol>, and
// a rollup list after the activity log caught those entries (bug-75edcb53).
// Entries already caught that way move back to the end of the activity log,
// because removing the old section would otherwise drop them. With no
// activity log the section goes before </article>, as it always did.
func placeRollup(content, section string) (string, error) {
	var caught []string
	content = existingRollupRe.ReplaceAllStringFunc(content, func(old string) string {
		caught = append(caught, activityEntryRe.FindAllString(old, -1)...)
		return ""
	})
	content = appendToActivityLog(content, caught)
	if idx := strings.Index(content, activityLogOpen); idx >= 0 {
		idx = strings.LastIndex(content[:idx], "\n") + 1
		return content[:idx] + section + content[idx:], nil
	}
	idx := strings.LastIndex(content, "</article>")
	if idx == -1 {
		return "", errNoArticle
	}
	return content[:idx] + section + content[idx:], nil
}

// appendToActivityLog inserts entries just before the </ol> that closes the
// activity log list, skipping any whose event ID the log already holds.
func appendToActivityLog(content string, entries []string) string {
	start := strings.Index(content, activityLogOpen)
	if len(entries) == 0 || start < 0 {
		return content
	}
	end := strings.Index(content[start:], "</section>")
	if end < 0 {
		return content
	}
	closeIdx := strings.LastIndex(content[start:start+end], "</ol>")
	if closeIdx < 0 {
		return content
	}
	closeIdx += start
	held := content[start:closeIdx]
	var b strings.Builder
	for _, li := range entries {
		id := activityEntryRe.FindStringSubmatch(li)[1]
		if strings.Contains(held, `data-event-id="`+id+`"`) {
			continue
		}
		held += li
		b.WriteString("                " + li + "\n")
	}
	if b.Len() == 0 {
		return content
	}
	at := strings.LastIndex(content[:closeIdx], "\n") + 1
	if strings.TrimSpace(content[at:closeIdx]) != "" {
		// </ol> shares its line with other markup: give the entries their own lines.
		return content[:closeIdx] + "\n" + b.String() + "            " + content[closeIdx:]
	}
	return content[:at] + b.String() + content[at:]
}
