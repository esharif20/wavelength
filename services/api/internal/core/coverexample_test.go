package core_test

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func docx(t *testing.T, xml string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(xml)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Cover v2 part 2: an example letter can be uploaded. The file is kept
// privately (deleted with the profile); its text becomes the kit's example,
// which tailor uses for style only.
func TestCoverExampleUploadKeepsTheFilePrivateAndTheTextAsTheExample(t *testing.T) {
	e := testutil.New()
	profileFor(t, e)
	if _, err := e.Core.SetCoverKit(ctx, "alice", store.CoverKit{Prompt: "Mine."}); err != nil {
		t.Fatal(err)
	}
	body := `<w:document><w:body><w:p><w:r><w:t>Dear team,</w:t></w:r></w:p><w:p><w:r><w:t xml:space="preserve">I built a </w:t></w:r><w:r><w:t>ledger &amp; more.</w:t></w:r></w:p></w:body></w:document>`
	k, err := e.Core.SetCoverExample(ctx, "alice", "../../My letter.docx", docx(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if k.Example != "Dear team,\n\nI built a ledger & more." || k.ExampleFile != "My letter.docx" || k.Prompt != "Mine." {
		t.Fatalf("%+v", k)
	}
	if b, _, err := e.Blob.Get(ctx, "private/alice/cover_example.docx"); err != nil || len(b) == 0 {
		t.Fatalf("stored: %v", err)
	}
	// A text file replaces it (and the old file).
	if k, err = e.Core.SetCoverExample(ctx, "alice", "note.txt", []byte("Hello,\r\n\r\nPlain words.")); err != nil || k.Example != "Hello,\n\nPlain words." {
		t.Fatalf("%+v %v", k, err)
	}
	if _, _, err := e.Blob.Get(ctx, "private/alice/cover_example.docx"); err == nil {
		t.Fatal("the old .docx is still there")
	}
	// Editing the example by hand drops the file's name: the text is no longer the file's.
	if k, err = e.Core.SetCoverKit(ctx, "alice", store.CoverKit{Prompt: "Mine.", Example: "Edited.", ExampleFile: "note.txt"}); err != nil || k.ExampleFile != "" {
		t.Fatalf("%+v %v", k, err)
	}
	if k, err = e.Core.DeleteCoverExample(ctx, "alice"); err != nil || k.Example != "" || k.Prompt != "Mine." {
		t.Fatalf("%+v %v", k, err)
	}
	if _, _, err := e.Blob.Get(ctx, "private/alice/cover_example.txt"); err == nil {
		t.Fatal("the file outlived its delete")
	}
	// Deleted with the profile.
	if _, err := e.Core.SetCoverExample(ctx, "alice", "note.txt", []byte("Hi.")); err != nil {
		t.Fatal(err)
	}
	if err := e.Core.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Blob.Get(ctx, "private/alice/cover_example.txt"); err == nil {
		t.Fatal("the file outlived the profile")
	}
}

func TestCoverExampleRefusesWhatItCannotRead(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.SetCoverExample(ctx, "alice", "a.txt", []byte("x")); codeOf(err) != "not_found" {
		t.Fatalf("no profile: %v", err)
	}
	profileFor(t, e)
	// A zip whose document inflates past the cap (a zip bomb) is refused, not read whole.
	bomb := docx(t, "<w:t>"+strings.Repeat("a", 3<<20)+"</w:t>")
	for name, data := range map[string][]byte{
		"a.pdf":      []byte("%PDF-1.4"),
		"a.exe":      []byte("MZ"),
		"a.txt":      {0xff, 0xfe, 0x00},
		"big.txt":    bytes.Repeat([]byte("a"), 1<<20+1),
		"long.txt":   []byte(strings.Repeat("é", 12001)),
		"empty.txt":  []byte("  \n "),
		"bad.docx":   []byte("not a zip"),
		"bomb.docx":  bomb,
		"empty.docx": docx(t, "<w:document/>"),
	} {
		if _, err := e.Core.SetCoverExample(ctx, "alice", name, data); codeOf(err) != "invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if k, _ := e.Core.CoverKit(ctx, "alice"); k.Example != "" {
		t.Fatalf("a refused file changed the kit: %+v", k)
	}
}
