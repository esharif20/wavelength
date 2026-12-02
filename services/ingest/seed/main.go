// Command seed loads tech companies and the Home Office sponsor register into
// Firestore. Run from services/ingest:
//
//	go run ./seed -sponsors register.csv -slugs ../../seed/tech-companies.json -dry-run
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"cloud.google.com/go/firestore"

	"github.com/esharif20/wavelength/services/ingest/internal/seed"
)

func main() {
	sponsors := flag.String("sponsors", "", "path to the Home Office sponsor register CSV")
	slugs := flag.String("slugs", "", "comma-separated company lists: curated .json or Workable .xml")
	country := flag.String("country", "GB", "keep only Workable jobs in this country")
	project := flag.String("project", os.Getenv("GOOGLE_CLOUD_PROJECT"), "GCP project (default GOOGLE_CLOUD_PROJECT)")
	dry := flag.Bool("dry-run", false, "parse and count without writing")
	flag.Parse()
	if err := run(*sponsors, *slugs, *country, *project, *dry); err != nil {
		log.Fatal(err)
	}
}

func run(sponsors, slugs, country, project string, dry bool) error {
	var lists [][]seed.Company
	for _, p := range strings.Split(slugs, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		var l []seed.Company
		if strings.HasSuffix(strings.ToLower(p), ".xml") {
			l, err = seed.ParseWorkable(f, country)
		} else {
			l, err = seed.ParseSlugs(f)
		}
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		lists = append(lists, l)
	}
	if len(lists) == 0 {
		return fmt.Errorf("-slugs is required")
	}
	var reg *seed.Register
	if sponsors != "" {
		f, err := os.Open(sponsors)
		if err != nil {
			return err
		}
		reg, err = seed.ParseSponsors(f)
		f.Close()
		if err != nil {
			return err
		}
		fmt.Printf("sponsor register: %d organisations\n", reg.Len())
	}
	merged := seed.Merge(lists...)

	ctx := context.Background()
	var w seed.Writer
	if !dry {
		if project == "" {
			return fmt.Errorf("-project or GOOGLE_CLOUD_PROJECT is required unless -dry-run")
		}
		c, err := firestore.NewClient(ctx, project)
		if err != nil {
			return err
		}
		defer c.Close()
		w = seed.FirestoreWriter{Client: c}
	}
	st, err := seed.Run(ctx, w, merged, reg)
	if err != nil {
		return err
	}
	verb := "wrote"
	if dry {
		verb = "would write"
	}
	fmt.Printf("%s %d companies, %d sponsors\n", verb, st.Companies, st.Sponsors)
	return nil
}
