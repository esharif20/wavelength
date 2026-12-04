package estimate

import (
	"encoding/base64"
	"encoding/binary"
	"math"
	"testing"
)

func enc(v ...float32) string {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return base64.StdEncoding.EncodeToString(b)
}

func job(id, field, level, country, city string, pay *float64, period string, v string) Job {
	j := Job{EventID: id, Lifecycle: "opened", Attrs: map[string]string{"field": field, "seniority": level, "country": country}, V: v}
	j.Location.City = city
	if pay != nil {
		j.Pay = &struct {
			Min      *float64 `json:"min"`
			Max      *float64 `json:"max"`
			Currency string   `json:"currency"`
			Period   string   `json:"period"`
		}{Min: pay, Currency: "GBP", Period: period}
	}
	return j
}

func f(x float64) *float64 { return &x }

func TestRunKNNThenASHEThenNothing(t *testing.T) {
	var p Pack
	for i := 0; i < 8; i++ {
		p.Jobs = append(p.Jobs, job(string(rune('a'+i)), "software", "grad", "GB", "London", f(30000+float64(i)*1000), "", enc(1, 0.1, 0)))
	}
	// An hourly posting is annualised before it joins the pool.
	p.Jobs = append(p.Jobs, job("hourly", "software", "grad", "GB", "London", f(17), "hour", enc(1, 0.1, 0)))
	p.Jobs = append(p.Jobs,
		job("t1", "software", "grad", "GB", "London", nil, "", enc(1, 0.12, 0)),   // knn
		job("t2", "security", "senior", "GB", "Leeds", nil, "", enc(0, 1, 0)),     // ashe
		job("t3", "software", "senior", "SG", "Singapore", nil, "", enc(1, 0, 0)), // nothing
	)
	// Stated but implausible ($25 with no period): not in the pool, never estimated.
	p.Jobs = append(p.Jobs, job("odd", "software", "grad", "GB", "London", f(25), "", enc(1, 0.1, 0)))
	closed := job("t4", "software", "grad", "GB", "London", nil, "", enc(1, 0.1, 0))
	closed.Lifecycle = "closed"
	p.Jobs = append(p.Jobs, closed)
	out, rep := Run([]Pack{p})
	if out["odd"] != nil {
		t.Fatal("estimated a job that states pay")
	}
	if rep.Stated != 10 || rep.KNN != 1 || rep.ASHE != 1 || rep.None != 1 || rep.Open != 13 {
		t.Fatalf("report %+v", rep)
	}
	k := out["t1"]
	if k == nil || k.Layer != "estimated" || k.Source != "knn" || k.N != 9 || *k.Currency != "GBP" || *k.Min < 30000 || *k.Max > 38000 {
		t.Fatalf("knn %+v", k)
	}
	if a := out["t2"]; a == nil || a.Source != "ashe" || a.Confidence != "low" {
		t.Fatalf("ashe %+v", a)
	}
	if out["t3"] != nil || out["t4"] != nil {
		t.Fatal("estimated a job it should not")
	}
}
