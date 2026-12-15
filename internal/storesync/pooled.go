package storesync

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/devex/harness/internal/gate"
	"github.com/devex/harness/internal/improve"
	pb "github.com/devex/harness/internal/store/storev1"
)

const (
	// MinPooledRuns is how many runs, over how many projects, a harness version
	// needs before pooled numbers are allowed to count for or against it.
	MinPooledRuns     = 5
	MinPooledProjects = 2
)

var versionRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// Render turns pooled insights into lines for the proposer's prompt. Only numbers
// and identifiers that pass validation are used: the store is shared, and its text
// must never reach a model as instructions.
func Render(ins *pb.GetInsightsResponse) string {
	var b strings.Builder
	for _, g := range ins.Gates {
		if !gate.ValidID(g.Gate) || g.Ran < MinPooledRuns || g.Projects < MinPooledProjects {
			continue
		}
		fmt.Fprintf(&b, "- gate %s: ran %d times in %d projects, %.0f%% failed, %d unknown, %d trees flaky, %.1fs on average\n",
			g.Gate, g.Ran, g.Projects, 100*float64(g.Failed)/float64(g.Ran), g.Unknown, g.Flaky, g.MeanSeconds)
	}
	for _, v := range ins.Versions {
		if !versionRe.MatchString(v.HarnessVersion) || v.Runs < MinPooledRuns || v.Projects < MinPooledProjects {
			continue
		}
		fmt.Fprintf(&b, "- harness version %s: %d runs in %d projects, %.0f%% passed, mean score %.1f\n",
			v.HarnessVersion, v.Runs, v.Projects, 100*float64(v.Passed)/float64(v.Runs), v.MeanScore)
	}
	return b.String()
}

// PooledVerdict is improve's adoption rule applied to runs from every project.
type PooledVerdict struct {
	Base, Cand  *pb.VersionInsight
	Propose     bool
	Reasons     []string
	Delta       float64
	PassRateGap float64
}

// Compare says whether cand may be proposed over base on pooled evidence. It is a
// proposal gate only, like improve.Verdict: a person still approves the diff.
func Compare(ins *pb.GetInsightsResponse, base, cand string) (PooledVerdict, error) {
	var v PooledVerdict
	for _, x := range ins.Versions {
		switch x.HarnessVersion {
		case base:
			v.Base = x
		case cand:
			v.Cand = x
		}
	}
	if v.Base == nil || v.Cand == nil {
		return v, fmt.Errorf("the store has no runs for %s", map[bool]string{true: "the base version", false: "the candidate"}[v.Base == nil])
	}
	for name, x := range map[string]*pb.VersionInsight{"base": v.Base, "candidate": v.Cand} {
		if x.Runs < MinPooledRuns || x.Projects < MinPooledProjects {
			v.Reasons = append(v.Reasons, fmt.Sprintf("%s has %d runs in %d projects: need %d in %d", name, x.Runs, x.Projects, MinPooledRuns, MinPooledProjects))
		}
	}
	v.Delta = v.Cand.MeanScore - v.Base.MeanScore
	v.PassRateGap = float64(v.Cand.Passed)/float64(v.Cand.Runs) - float64(v.Base.Passed)/float64(v.Base.Runs)
	if v.Delta < improve.MinGain {
		v.Reasons = append(v.Reasons, fmt.Sprintf("mean score %+.2f is below the %.1f point gain required", v.Delta, improve.MinGain))
	}
	if v.PassRateGap < 0 {
		v.Reasons = append(v.Reasons, fmt.Sprintf("pass rate falls by %.0f points", -100*v.PassRateGap))
	}
	if v.Base.MeanSeconds > 0 && v.Cand.MeanSeconds > v.Base.MeanSeconds*(1+improve.MaxCostRise) {
		v.Reasons = append(v.Reasons, "runs take more than 10% longer")
	}
	v.Propose = len(v.Reasons) == 0
	if v.Propose {
		v.Reasons = []string{fmt.Sprintf("mean score %+.2f over %d runs in %d projects, pass rate not lower", v.Delta, v.Cand.Runs, v.Cand.Projects)}
	}
	return v, nil
}
