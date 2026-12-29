package gitwatch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// graphQLAnswer is what gh api graphql prints. Message is set instead of the
// rest when GitHub refuses the whole call.
type graphQLAnswer struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
	Message string `json:"message"`
}

// fetchGraphQL is the one reader of GraphQL answers. It decodes the data into
// out and returns GitHub's errors. GitHub can send both: then out holds a
// part, the error is why the rest is missing, and the caller must say that
// what it shows is not complete.
func fetchGraphQL(ctx context.Context, r Runner, out any, args ...string) error {
	var answer graphQLAnswer
	if err := ghJSON(ctx, r, &answer, args...); err != nil {
		return err
	}
	var why []string
	if answer.Message != "" {
		why = append(why, answer.Message)
	}
	for _, e := range answer.Errors {
		why = append(why, e.Message)
	}
	if len(answer.Data) > 0 {
		if err := json.Unmarshal(answer.Data, out); err != nil {
			why = append(why, "unreadable GraphQL data: "+err.Error())
		}
	} else if len(why) == 0 {
		why = append(why, "GraphQL answer without data")
	}
	if len(why) > 0 {
		return errors.New(strings.Join(why, "; "))
	}
	return nil
}
