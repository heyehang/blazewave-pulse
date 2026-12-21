//go:build load

package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"
)

// runReport groups rows from one or more JSONL files by label, connections,
// rate and payload, and prints min / median / max per metric as Markdown.
func runReport(args []string) error {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	_ = fs.Parse(args)
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: pulse-bench report results.jsonl [more.jsonl ...]")
	}
	type key struct {
		label                string
		conns, rate, payload int
	}
	groups := map[key][]benchRow{}
	var order []key
	for _, path := range fs.Args() {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<26)
		for sc.Scan() {
			var r benchRow
			if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
				f.Close()
				return fmt.Errorf("%s: %w", path, err)
			}
			k := key{r.Label, r.Conns, r.Rate, r.Payload}
			if _, ok := groups[k]; !ok {
				order = append(order, k)
			}
			groups[k] = append(groups[k], r)
		}
		f.Close()
		if err := sc.Err(); err != nil {
			return err
		}
	}

	ms := func(ns float64) string { return time.Duration(ns).Round(10 * time.Microsecond).String() }
	num := func(v float64) string { return fmt.Sprintf("%.1f", v) }
	metrics := []struct {
		name string
		f    func(benchRow) float64
		fmt  func(float64) string
	}{
		{"arrival p99", func(r benchRow) float64 { return float64(r.P99Ns) }, ms},
		{"arrival p99.9", func(r benchRow) float64 { return float64(r.P999Ns) }, ms},
		{"server p99", func(r benchRow) float64 { return float64(r.Server.ServerP99Ns) }, ms},
		{"drain p90", func(r benchRow) float64 { return float64(r.Server.DrainP90Ns) }, ms},
		{"CPU µs/msg", func(r benchRow) float64 { return r.CPUUsPerMsg }, func(v float64) string { return fmt.Sprintf("%.2f", v) }},
		{"RSS MB", func(r benchRow) float64 { return float64(r.Server.After.RSSKB) / 1024 }, num},
	}
	fmt.Print("| label | conns | rate | payload | runs | delivered | knee |")
	for _, m := range metrics {
		fmt.Printf(" %s |", m.name)
	}
	fmt.Print("\n| --- | ---: | ---: | ---: | ---: | --- | --- |")
	for range metrics {
		fmt.Print(" --- |")
	}
	fmt.Println()
	for _, k := range order {
		rows := groups[k]
		full, knees := 0, map[string]int{}
		for _, r := range rows {
			if r.Received == r.Want {
				full++
			}
			if r.Knee != "" {
				knees[r.Knee]++
			}
		}
		fmt.Printf("| %s | %d | %d | %d | %d | %d/%d | %s |", k.label, k.conns, k.rate, k.payload, len(rows), full, len(rows), kneeSummary(knees))
		for _, m := range metrics {
			v := make([]float64, len(rows))
			for i, r := range rows {
				v[i] = m.f(r)
			}
			sort.Float64s(v)
			fmt.Printf(" %s / %s / %s |", m.fmt(v[0]), m.fmt(v[len(v)/2]), m.fmt(v[len(v)-1]))
		}
		fmt.Println()
	}
	return nil
}

func kneeSummary(knees map[string]int) string {
	if len(knees) == 0 {
		return "—"
	}
	names := make([]string, 0, len(knees))
	for k := range knees {
		names = append(names, k)
	}
	sort.Strings(names)
	out := ""
	for i, k := range names {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%s×%d", k, knees[k])
	}
	return out
}
