// Command resolve finds where each company's jobs can be read from and
// writes a JSON file for review. It seeds nothing. Run from services/ingest:
//
//	go run ./resolve -domains domains.txt -out resolved.json
//
// domains.txt holds one "domain[,Company Name]" per line. Class A and B
// rows carry a seed row to paste into seed/graduate-employers.json.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/resolve"
)

func main() {
	in := flag.String("domains", "", "file of domain[,name] lines")
	out := flag.String("out", "resolved.json", "where to write the results")
	ua := flag.String("ua", "wavelength-job-radar/1.0", "User-Agent sent to every site")
	flag.Parse()
	f, err := os.Open(*in)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	c := fetch.New(*ua)
	c.Interval = 2 * time.Second
	r := resolve.Resolver{Getter: c}
	var res []resolve.Result
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		domain, name, _ := strings.Cut(line, ",")
		x := r.Resolve(context.Background(), domain, strings.TrimSpace(name))
		log.Printf("%s: class %s %s %s (%s)", x.Domain, x.Class, x.ATS, x.Slug, x.Reason)
		res = append(res, x)
	}
	b, _ := json.MarshalIndent(res, "", " ")
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
}
