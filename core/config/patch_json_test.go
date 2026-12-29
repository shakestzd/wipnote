package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func randomValue(r *rand.Rand, depth int) any {
	switch n := r.IntN(6); {
	case depth > 0 && n < 2:
		object := map[string]any{}
		for range r.IntN(4) {
			object[fmt.Sprintf("k%d<\"", r.IntN(5))] = randomValue(r, depth-1)
		}
		return object
	case depth > 0 && n < 4:
		items := []any{}
		for range r.IntN(5) {
			items = append(items, randomValue(r, depth-1))
		}
		return items
	case n == 4:
		return json.Number(fmt.Sprint(r.IntN(3)))
	}
	return []any{"a,]", "b\n}", nil, true}[r.IntN(4)]
}

// Whatever the layout, the result is the wanted value and stays valid.
func TestPatchReachesTheWantedValue(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 20000 {
		have, want := map[string]any{"x": randomValue(r, 3)}, map[string]any{"x": randomValue(r, 3)}
		live, err := encodeJSON(have)
		if err != nil {
			t.Fatal(err)
		}
		switch i % 3 {
		case 1:
			var short bytes.Buffer
			_ = json.Compact(&short, live)
			live = short.Bytes()
		case 2:
			live = bytes.ReplaceAll(live, []byte("\n"), []byte("\r\n"))
		}
		out, err := patchJSON(live, have, want)
		if err != nil {
			t.Fatalf("%s: %v", live, err)
		}
		if got, err := decodeJSON(out); err != nil || !reflect.DeepEqual(got, any(want)) {
			t.Fatalf("live %s\ngot %s\nwant %v\n%v", live, out, want, err)
		}
		if same, err := patchJSON(live, have, have); err != nil || !bytes.Equal(same, live) {
			t.Fatalf("no change rewrote %s", live)
		}
	}
}

func TestPatchFollowsTheLayout(t *testing.T) {
	const live = "{\r\n\t\"b\": {\r\n\t\t\"y\": [\r\n\t\t\t1,\r\n\t\t\t2\r\n\t\t]\r\n\t}\r\n}\r\n"
	have, _ := decodeJSON([]byte(live))
	want, _ := decodeJSON([]byte(`{"b":{"y":[1,3,2],"z":{"q":1}}}`))
	out, err := patchJSON([]byte(live), have, want)
	expected := strings.Replace(live, "1,\r\n", "1,\r\n\t\t\t3,\r\n", 1)
	expected = strings.Replace(expected, "\t\t]", "\t\t],\r\n\t\t\"z\": {\r\n\t\t\t\"q\": 1\r\n\t\t}", 1)
	if err != nil || string(out) != expected {
		t.Errorf("got\n%q\nwant\n%q\n%v", out, expected, err)
	}
}
