package config

// how says what may pass for one value. The zero value hides it.
type how int

const (
	hide       how = iota
	flag           // a boolean
	number         // a number
	word           // a short name without spaces: a model, a mode, a version
	moment         // a date, or a date and a time
	matcher        // a pattern of tool names
	link           // a URL
	permission     // a permission rule: Tool or Tool(arguments)
	object         // fields lists the known keys
	dictionary     // any key name, each value by each
	list           // each item by each
)

type rule struct {
	how    how
	fields map[string]rule
	each   *rule
}

func fields(known map[string]rule) rule { return rule{how: object, fields: known} }
func each(kind how, r rule) rule        { return rule{how: kind, each: &r} }

// names keeps the key names and hides every value, for env and headers.
var names = each(dictionary, rule{})

// The keys whose values may be shown and stored. Every other key keeps only
// its name, its type and its count. Add a key only when nobody can put a
// credential or a private path in it.
var (
	marketplaces = each(dictionary, fields(map[string]rule{
		"source": fields(map[string]rule{
			"source": {how: word}, "repo": {how: word}, "url": {how: link}, "ref": {how: word},
		}),
		"autoUpdate": {how: flag}, "lastUpdated": {how: moment},
	}))
	hookList = each(list, fields(map[string]rule{
		"matcher": {how: matcher},
		"hooks": each(list, fields(map[string]rule{
			"type": {how: word}, "command": {}, "args": {},
			"url": {}, "headers": names, "timeout": {how: number},
			"async": {how: flag}, "once": {how: flag},
		})),
	}))
	servers = each(dictionary, fields(map[string]rule{
		"type": {how: word}, "command": {}, "args": {},
		"url": {how: link}, "env": names, "headers": names,
		"timeout": {how: number}, "disabled": {how: flag},
	}))
	safeKeys = map[string]rule{
		"settings": fields(map[string]rule{
			"$schema": {how: link}, "model": {how: word}, "theme": {how: word},
			"outputStyle": {how: word}, "language": {how: word}, "effortLevel": {how: word},
			"autoUpdatesChannel": {how: word}, "cleanupPeriodDays": {how: number},
			"includeCoAuthoredBy": {how: flag}, "alwaysThinkingEnabled": {how: flag},
			"disableAllHooks": {how: flag}, "enableAllProjectMcpServers": {how: flag},
			"enabledMcpjsonServers":  each(list, rule{how: word}),
			"disabledMcpjsonServers": each(list, rule{how: word}),
			"enabledPlugins":         each(dictionary, rule{how: flag}),
			"skillOverrides":         each(dictionary, rule{how: word}),
			"extraKnownMarketplaces": marketplaces,
			"env":                    names,
			"hooks":                  each(dictionary, hookList),
			"statusLine": fields(map[string]rule{
				"type": {how: word}, "command": {}, "padding": {how: number},
			}),
			"permissions": fields(map[string]rule{
				"allow": each(list, rule{how: permission}), "ask": each(list, rule{how: permission}),
				"deny": each(list, rule{how: permission}), "defaultMode": {how: word},
				"disableBypassPermissionsMode": {how: word},
			}),
		}),
		"mcp":   fields(map[string]rule{stateKey: servers}),
		"state": fields(map[string]rule{stateKey: servers}),
		"plugins": fields(map[string]rule{
			"version": {how: number},
			"plugins": each(dictionary, each(list, fields(map[string]rule{
				"scope": {how: word}, "version": {how: word}, "installedAt": {how: moment},
				"lastUpdated": {how: moment},
			}))),
		}),
		"marketplaces": marketplaces,
	}
)

// stateKey is the only part of the harness's state file that config commands
// read, change or restore. The rest holds other projects and session data.
const stateKey = "mcpServers"
