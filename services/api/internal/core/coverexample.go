package core

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// MaxCoverExampleBytes caps an uploaded example letter (Cover v2 part 2).
const MaxCoverExampleBytes = 1 << 20

// maxDocxXML caps how much of a .docx's document.xml is inflated, so a zip
// bomb is refused rather than read whole.
const maxDocxXML = 2 << 20

var exampleExts = []string{"txt", "md", "docx"}

func coverExampleKey(uid, ext string) string { return privatePrefix(uid) + "cover_example." + ext }

// SetCoverExample stores an uploaded example letter privately and makes its
// text the kit's example (used by tailor for style only). The bytes are the
// owner's own letter: never logged.
func (s *Service) SetCoverExample(ctx context.Context, uid, name string, data []byte) (store.CoverKit, error) {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	if r := []rune(name); len(r) > 100 {
		name = string(r[len(r)-100:])
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if len(data) > MaxCoverExampleBytes {
		return store.CoverKit{}, errf("invalid", "the example letter is at most 1 MB")
	}
	var text string
	switch ext {
	case "txt", "md":
		if !utf8.Valid(data) {
			return store.CoverKit{}, errf("invalid", "the example letter is not UTF-8 text")
		}
		text = string(data)
	case "docx":
		t, err := docxText(data)
		if err != nil {
			return store.CoverKit{}, errf("invalid", "could not read that .docx: %v", err)
		}
		text = t
	default:
		return store.CoverKit{}, errf("invalid", "the example letter is a .txt, .md or .docx file")
	}
	text = strings.TrimSpace(regexp.MustCompile(`\n{3,}`).ReplaceAllString(strings.ReplaceAll(text, "\r", ""), "\n\n"))
	if text == "" {
		return store.CoverKit{}, errf("invalid", "no text found in the example letter")
	}
	if utf8.RuneCountInString(text) > maxCoverKitText {
		return store.CoverKit{}, errf("invalid", "the example letter's text is at most %d characters", maxCoverKitText)
	}
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return store.CoverKit{}, s.profileNotFound(uid)
	} else if err != nil {
		return store.CoverKit{}, err
	}
	if err := s.Blob.Put(ctx, coverExampleKey(uid, ext), data); err != nil {
		return store.CoverKit{}, err
	}
	for _, x := range exampleExts {
		if x != ext {
			if err := s.Blob.Delete(ctx, coverExampleKey(uid, x)); err != nil {
				return store.CoverKit{}, err
			}
		}
	}
	k := store.CoverKit{}
	if p.Cover != nil {
		k = *p.Cover
	}
	k.Example, k.ExampleFile = text, name
	p.Cover = &k
	return k, s.Store.PutProfile(ctx, p)
}

// DeleteCoverExample removes the uploaded file and clears the example.
func (s *Service) DeleteCoverExample(ctx context.Context, uid string) (store.CoverKit, error) {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Status == store.ProfileDeleting) {
		return store.CoverKit{}, s.profileNotFound(uid)
	} else if err != nil {
		return store.CoverKit{}, err
	}
	for _, x := range exampleExts {
		if err := s.Blob.Delete(ctx, coverExampleKey(uid, x)); err != nil {
			return store.CoverKit{}, err
		}
	}
	k := store.CoverKit{}
	if p.Cover != nil {
		k = *p.Cover
	}
	k.Example, k.ExampleFile = "", ""
	p.Cover = &k
	return k, s.Store.PutProfile(ctx, p)
}

// docxText reads the paragraphs of word/document.xml: the text of each w:t,
// one blank line between w:p. Nothing else in the package is opened.
func docxText(data []byte) (string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("not a .docx")
	}
	var doc *zip.File
	for _, f := range z.File {
		if f.Name == "word/document.xml" {
			doc = f
		}
	}
	if doc == nil {
		return "", errors.New("no document in it")
	}
	rc, err := doc.Open()
	if err != nil {
		return "", errors.New("unreadable document")
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxDocxXML+1))
	if err != nil {
		return "", errors.New("unreadable document")
	}
	if len(raw) > maxDocxXML {
		return "", errors.New("the document is too large")
	}
	d := xml.NewDecoder(bytes.NewReader(raw))
	var out, para strings.Builder
	inText := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		} else if err != nil {
			return "", errors.New("malformed document")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				inText = true
			} else if t.Name.Local == "tab" {
				para.WriteString(" ")
			} else if t.Name.Local == "br" {
				para.WriteString("\n")
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				inText = false
			} else if t.Name.Local == "p" {
				if p := strings.TrimSpace(para.String()); p != "" {
					if out.Len() > 0 {
						out.WriteString("\n\n")
					}
					out.WriteString(p)
				}
				para.Reset()
			}
		case xml.CharData:
			if inText {
				para.Write(t)
			}
		}
	}
	if p := strings.TrimSpace(para.String()); p != "" {
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(p)
	}
	return out.String(), nil
}
