package cloudgate

import "strings"

// parsed is a command's words, split as its tool splits them.
type parsed struct {
	operands []string
	values   map[string][]string // a flag's values, by its name as it was written
}

// parse splits args, and refuses a flag that the table does not hold. It looks
// at every word, also at a flag's value and after --: a tool can take a word for
// a value that another version reads as a flag.
func (t table) parse(args []string) (parsed, error) {
	p := parsed{values: map[string][]string{}}
	for _, w := range args {
		if isFlag(w) {
			if _, _, known := t.flag(w); !known {
				name, _, _ := strings.Cut(w, "=")
				return p, refuse("%s is not a flag that is known to keep the work here. If it does, a newer wipnote may know it", name)
			}
		}
	}
	for i := 0; i < len(args); i++ {
		w := args[i]
		if w == "--" {
			p.operands = append(p.operands, args[i+1:]...)
			break
		}
		if !isFlag(w) {
			p.operands = append(p.operands, w)
			continue
		}
		f, value, _ := t.flag(w)
		if value != "" {
			p.values[f.name] = append(p.values[f.name], value)
			continue
		}
		n := f.takes(args[i+1:])
		p.values[f.name] = append(p.values[f.name], args[i+1:i+1+n]...)
		i += n
	}
	return p, nil
}

// flag is the flag a word ends with: the last one of short flags written
// together.
type flag struct {
	name   string
	arity  arity
	inline bool // the word holds the value
}

// takes is how many of the next words are the flag's values.
func (f flag) takes(next []string) int {
	if f.inline || f.arity == none || len(next) == 0 {
		return 0
	}
	if f.arity == one {
		return 1
	}
	n := 0
	for n < len(next) && !strings.HasPrefix(next[n], "-") && (f.arity == many || n == 0) {
		n++
	}
	return n
}

// flag reads one word: --name, --name=value, -n, -nvalue, or -abn for short
// flags together. known is false when any part is not in the table.
func (t table) flag(w string) (f flag, value string, known bool) {
	if strings.HasPrefix(w, "--") {
		name, value, inline := strings.Cut(w, "=")
		a, known := t[name]
		return flag{name, a, inline}, value, known
	}
	for i, c := range w[1:] {
		name := "-" + string(c)
		a, known := t[name]
		if !known {
			return flag{}, "", false
		}
		f = flag{name: name, arity: a}
		if rest := w[1+i+len(string(c)):]; a != none && rest != "" {
			f.inline = true
			return f, strings.TrimPrefix(rest, "="), true
		}
	}
	return f, "", true
}
