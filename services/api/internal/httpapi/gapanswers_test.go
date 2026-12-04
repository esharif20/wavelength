package httpapi_test

import (
	"strings"
	"testing"
)

// Cover v5: gap answers are the owner's own, checked, survive a profile PUT, and go with the profile.
func TestGapAnswersAreOwnerOnlyCheckedAndDeletedWithProfile(t *testing.T) {
	h := newHarness(t, "dev")
	alice, bob := creds{user: "alice"}, creds{user: "bob"}
	h.mustJSON(h.do("POST", "/profile/cv", map[string]any{"tex": "x"}, alice), 200, nil)
	var prof struct {
		Bullets []struct{ Section string } `json:"bullets"`
	}
	h.mustJSON(h.do("GET", "/profile", nil, alice), 200, &prof)
	section := ""
	if len(prof.Bullets) > 0 {
		section = prof.Bullets[0].Section
	}
	var a struct{ ID, Text, Requirement, Section string }
	h.mustJSON(h.do("PUT", "/profile/evidence", map[string]any{"text": "Ran the on-call rota for a year", "requirement": "on-call experience", "section": section}, alice), 200, &a)
	if len(a.ID) != 16 || a.Section != section {
		t.Fatalf("%+v", a)
	}
	for _, bad := range []map[string]any{{"text": "", "requirement": "x"}, {"text": strings.Repeat("a", 281), "requirement": "x"},
		{"text": "x", "requirement": ""}, {"text": "x", "requirement": "r", "section": "Not a section"}, {"id": "nope", "text": "x", "requirement": "r"}} {
		if w := h.do("PUT", "/profile/evidence", bad, alice); w.Code != 400 {
			t.Fatalf("%v: %d %s", bad, w.Code, w.Body)
		}
	}
	// A full profile PUT does not wipe answers: they live in their own doc.
	_ = h.do("PUT", "/profile/learn", map[string]any{}, alice)
	var list struct {
		Answers []struct{ ID, Text string } `json:"answers"`
	}
	h.mustJSON(h.do("GET", "/profile/evidence", nil, alice), 200, &list)
	if len(list.Answers) != 1 || list.Answers[0].Text != "Ran the on-call rota for a year" {
		t.Fatalf("%+v", list)
	}
	h.mustJSON(h.do("GET", "/profile/evidence", nil, bob), 200, &list)
	if len(list.Answers) != 0 {
		t.Fatalf("bob sees alice's answers: %+v", list)
	}
	if w := h.do("DELETE", "/profile/evidence?id="+a.ID, nil, bob); w.Code != 204 {
		t.Fatalf("bob delete: %d", w.Code)
	}
	h.mustJSON(h.do("GET", "/profile/evidence", nil, alice), 200, &list)
	if len(list.Answers) != 1 {
		t.Fatal("bob's delete touched alice's answer")
	}
	if w := h.do("DELETE", "/profile/evidence?id="+a.ID, nil, alice); w.Code != 204 {
		t.Fatalf("delete: %d", w.Code)
	}
	h.mustJSON(h.do("GET", "/profile/evidence", nil, alice), 200, &list)
	if len(list.Answers) != 0 {
		t.Fatalf("after delete: %+v", list)
	}
	h.mustJSON(h.do("PUT", "/profile/evidence", map[string]any{"text": "Led the migration", "requirement": "leadership"}, alice), 200, &a)
	if w := h.do("DELETE", "/profile", nil, alice); w.Code != 204 {
		t.Fatalf("delete profile: %d", w.Code)
	}
	h.mustJSON(h.do("GET", "/profile/evidence", nil, alice), 200, &list)
	if len(list.Answers) != 0 {
		t.Fatalf("answers outlived the profile: %+v", list)
	}
	if w := h.do("PUT", "/profile/evidence", map[string]any{"text": "x", "requirement": "r"}, alice); w.Code != 404 {
		t.Fatalf("put without a profile: %d", w.Code)
	}
}
