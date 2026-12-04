package store

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

func TestRawPathSortsByDayAndTime(t *testing.T) {
	a := RawPath("oracle:jpmc.fa.oraclecloud.com:CX_1001", time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC))
	b := RawPath("oracle:jpmc.fa.oraclecloud.com:CX_1001", time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	if !strings.HasPrefix(a, "raw/ingest/oracle:jpmc.fa.oraclecloud.com:CX_1001/2026-12-04/") || a >= b {
		t.Fatalf("%s %s", a, b)
	}
}

func TestRawRoundTrip(t *testing.T) {
	ps := []jobs.Posting{{Source: "greenhouse", SourceID: "1", Title: "Analyst", Salary: jobs.NewPay(30000, 35000, "GBP", "year", jobs.PayStructured, "x")}}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	json.NewEncoder(gz).Encode(ps)
	gz.Close()
	got, err := decodeRaw(&buf)
	if err != nil || len(got) != 1 || got[0].Title != "Analyst" || *got[0].Salary.AnnualMax != 35000 {
		t.Fatalf("%+v %v", got, err)
	}
}
