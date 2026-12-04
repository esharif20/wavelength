package store

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"cloud.google.com/go/storage"
	"google.golang.org/api/iterator"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

// Raw keeps each publishing poll's parsed postings in GCS at
// raw/ingest/{source id}/{date}/{unix nanos}.json.gz, for backfill and
// replay after a parser or pipeline change. A bucket lifecycle rule is
// what expires them.
type Raw struct {
	B *storage.BucketHandle
}

func rawPrefix(sourceID string) string {
	return "raw/ingest/" + strings.ReplaceAll(sourceID, "/", "_") + "/"
}

// RawPath is the object a poll's postings go to.
func RawPath(sourceID string, at time.Time) string {
	at = at.UTC()
	return fmt.Sprintf("%s%s/%d.json.gz", rawPrefix(sourceID), at.Format("2006-01-02"), at.UnixNano())
}

func (r Raw) PutRaw(ctx context.Context, sourceID string, at time.Time, ps []jobs.Posting) (string, error) {
	path := RawPath(sourceID, at)
	w := r.B.Object(path).NewWriter(ctx)
	w.ContentType = "application/json"
	w.ContentEncoding = "gzip"
	gz := gzip.NewWriter(w)
	if err := json.NewEncoder(gz).Encode(ps); err != nil {
		w.Close()
		return "", err
	}
	if err := gz.Close(); err != nil {
		w.Close()
		return "", err
	}
	return "gs://" + r.B.BucketName() + "/" + path, w.Close()
}

// Since returns the stored polls of a source from day on (UTC date),
// oldest first, each poll's postings in order.
func (r Raw) Since(ctx context.Context, sourceID string, day string) ([][]jobs.Posting, error) {
	it := r.B.Objects(ctx, &storage.Query{Prefix: rawPrefix(sourceID), StartOffset: rawPrefix(sourceID) + day})
	var out [][]jobs.Posting
	for {
		a, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return nil, err
		}
		rd, err := r.B.Object(a.Name).ReadCompressed(true).NewReader(ctx)
		if err != nil {
			return nil, err
		}
		ps, err := decodeRaw(rd)
		rd.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a.Name, err)
		}
		out = append(out, ps)
	}
	return out, nil
}

func decodeRaw(r io.Reader) ([]jobs.Posting, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	var ps []jobs.Posting
	return ps, json.NewDecoder(gz).Decode(&ps)
}
