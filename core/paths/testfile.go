package paths

import "regexp"

// testFileRe matches the test-file names of the languages wipnote meets: Go's
// _test.go suffix, Python's test_*.py and *_test.py, and the *.test and *.spec
// files of JavaScript and TypeScript. It judges the name, not the content.
var testFileRe = regexp.MustCompile(`(?i)(_test\.go|(^|/)test_[^/]+\.py|_test\.py|\.(test|spec)\.[jt]sx?)$`)

// IsTestFile reports whether path is named like a test file.
func IsTestFile(path string) bool { return testFileRe.MatchString(path) }
