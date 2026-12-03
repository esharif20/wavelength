package store

import (
	"encoding/json"
	"strings"
	"testing"
)

// The tailor service writes alternatives and draws_on into the tailoring doc;
// the api must pass them through to the web unchanged (JR-68b, JR-68c).
func TestRungKeepsAlternativesAndDrawsOn(t *testing.T) {
	in := `{"text":"a","why":"","adds_facts":false,"guard":{"ok":true,"new_tokens":[],"claim_ok":true},"fit":0.5,"addresses":[0],` +
		`"alternatives":[{"text":"a","why":"","adds_facts":false,"guard":{"ok":true,"new_tokens":[],"claim_ok":true},"fit":0.5,"addresses":[0],"draws_on":{"bullet_id":"b1","score":0.8}}],` +
		`"draws_on":{"bullet_id":null,"score":0.4}}`
	var r Rung
	if err := json.Unmarshal([]byte(in), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Alternatives) != 1 || *r.Alternatives[0].DrawsOn.BulletID != "b1" || r.DrawsOn.BulletID != nil || r.DrawsOn.Score != 0.4 {
		t.Fatalf("%+v", r)
	}
	out, _ := json.Marshal(r)
	var back map[string]any
	_ = json.Unmarshal(out, &back)
	if d := back["draws_on"].(map[string]any); d["bullet_id"] != nil {
		t.Fatalf("null bullet_id must stay null: %s", out)
	}
}

// e2e-live #8: a refused rung carries the claim check's words, so the editor can say what was added.
func TestGuardKeepsTheClaimCheckWords(t *testing.T) {
	in := `{"ok":false,"new_tokens":[],"claim_ok":false,"reasons":["claim_check"],"unsupported":["attention to detail"]}`
	var g Guard
	if err := json.Unmarshal([]byte(in), &g); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(g)
	if !json.Valid(out) || !strings.Contains(string(out), `"unsupported":["attention to detail"]`) {
		t.Fatalf("%s", out)
	}
}
