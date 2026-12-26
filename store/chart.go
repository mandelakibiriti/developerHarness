package store

import (
	"fmt"
	"html/template"
	"strings"
	"time"

	pb "github.com/devex/harness/store/storev1"
)

// tokenChart draws tokens per day for the last `days` days as bars in
// HTML, so its text stays readable at every width: one series in the accent
// colour, so no legend; each bar names its day and value on hover and focus,
// and the by-day table is the table view. Days with no sessions draw no bar.
func tokenChart(byDay []*pb.SessionDay, days int, today time.Time) template.HTML {
	per := map[string]*pb.SessionDay{}
	var peak int64
	for _, d := range byDay {
		per[d.Day] = d
		peak = max(peak, d.Tokens)
	}
	if peak == 0 {
		return ""
	}
	top := niceCeil(peak)
	esc := template.HTMLEscapeString
	var b strings.Builder
	fmt.Fprintf(&b, `<figure class="bars" aria-label="Tokens per day, last %d days. The busiest day had %s.">`, days, tokLabel(peak))
	fmt.Fprintf(&b, `<div class="bars-y" aria-hidden="true"><span>%s</span><span>%s</span><span>0</span></div><div class="bars-plot">`, tokLabel(top), tokLabel(top/2))
	start := today.UTC().AddDate(0, 0, -(days - 1))
	for i := range days {
		day := start.AddDate(0, 0, i)
		d := per[day.Format("2006-01-02")]
		if d == nil || d.Tokens == 0 {
			b.WriteString(`<span class="col"></span>`)
			continue
		}
		unit := "sessions"
		if d.Sessions == 1 {
			unit = "session"
		}
		label := fmt.Sprintf("%s: %s tokens, %d %s, %s", day.Format("Mon Jan 2"), tokLabel(d.Tokens), d.Sessions, unit, usdLabel(d.CostUsd))
		// Heights snap to 2% steps, as classes: the page policy allows no inline styles.
		step := max(int(float64(d.Tokens)/float64(top)*50+0.5), 1)
		fmt.Fprintf(&b, `<span class="col" tabindex="0" role="img" aria-label="%s" data-tip="%s"><i class="h%d"></i></span>`, esc(label), esc(label), step*2)
	}
	fmt.Fprintf(&b, `</div><div class="bars-x" aria-hidden="true"><span>%s</span><span>%s</span><span>%s</span></div></figure>`,
		start.Format("Jan 2"), start.AddDate(0, 0, days/2).Format("Jan 2"), today.UTC().Format("Jan 2"))
	return template.HTML(b.String())
}

// niceCeil rounds up to 1, 2 or 5 times a power of ten.
func niceCeil(n int64) int64 {
	p := int64(1)
	for p*10 <= n {
		p *= 10
	}
	for _, m := range []int64{1, 2, 5, 10} {
		if m*p >= n {
			return m * p
		}
	}
	return 10 * p
}

func tokLabel(n int64) string   { return viewFuncs["tok"].(func(int64) string)(n) }
func usdLabel(v float64) string { return viewFuncs["usd"].(func(float64) string)(v) }
