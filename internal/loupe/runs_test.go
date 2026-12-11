package loupe

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/secondshift-labs/gadfly/internal/proc"
	"github.com/secondshift-labs/gadfly/internal/testutil/standin"
)

func TestProbeReadsTheVersionAndRefusesALoupeThatIsBrokenOrOld(t *testing.T) {
	for name, c := range map[string]struct {
		answer  standin.Answer
		version string
		fails   string
	}{
		"a release":            {standin.Answer{Stdout: `{"loupe":1,"loupeVersion":"0.26.0"}`}, "0.26.0", ""},
		"a release with a v":   {standin.Answer{Stdout: `{"loupe":1,"loupeVersion":"v1.2.3"}`}, "v1.2.3", ""},
		"a build from source":  {standin.Answer{Stdout: `{"loupe":1,"loupeVersion":"dev"}`}, "dev", ""},
		"a version on a crash": {standin.Answer{Stdout: `{"loupe":1,"loupeVersion":"0.30.1"}`, Status: 1}, "0.30.1", ""},
		"nothing printed":      {standin.Answer{Status: 1}, "", "`loupe --version --json` crashed or printed no version — run `which -a loupe` and remove the stale entry ahead of loupe 0.26.0 or later on PATH"},
		"no version in JSON":   {standin.Answer{Stdout: `{"loupe":1}`}, "", "crashed or printed no version"},
		"text that is no JSON": {standin.Answer{Stdout: "loupe 0.26.0\n"}, "", "crashed or printed no version"},
		"a version of no form": {standin.Answer{Stdout: `{"loupeVersion":"latest"}`}, "", "loupe reports version 'latest', which is not x.y.z — run `which -a loupe` to find which binary answered"},
		"an old release": {standin.Answer{Stdout: `{"loupeVersion":"0.25.9"}`}, "",
			"loupe 0.25.9 is older than 0.26.0 — reinstall it with `curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh` (if mise installed it, run `mise unuse -g github:eriksaulnier/loupe` first), then `which -a loupe` to check nothing older shadows it"},
	} {
		t.Run(name, func(t *testing.T) {
			d := standin.New(t)
			d.Add("loupe", c.answer)
			got, err := Client{Run: proc.OS{}}.Probe(context.Background())
			if got != c.version || (err == nil) != (c.fails == "") || (err != nil && !strings.Contains(err.Error(), c.fails)) {
				t.Errorf("Probe = %q, %v; want %q and an error that holds %q", got, err, c.version, c.fails)
			}
			if calls := d.Calls("loupe"); !reflect.DeepEqual(calls, [][]string{{"--version", "--json"}}) {
				t.Errorf("calls = %q", calls)
			}
		})
	}
}

// Probe refuses a loupe below the floor by the rule of doctor's check, so the two agree on any floor: a patch
// below it, and an older major, are both refused.
func TestProbeAgreesWithDoctorOnAnyFloor(t *testing.T) {
	for _, c := range []struct {
		version, floor string
		ok             bool
	}{
		{"0.26.1", "0.26.2", false}, {"0.26.2", "0.26.2", true},
		{"0.30.0", "1.1.0", false}, {"1.0.9", "1.1.0", false}, {"1.1.0", "1.1.0", true}, {"2.0.0", "1.1.0", true},
	} {
		d := standin.New(t)
		d.Add("loupe", standin.Answer{Stdout: `{"loupeVersion":"` + c.version + `"}`})
		_, err := Client{Run: proc.OS{}}.probe(context.Background(), c.floor)
		doctor, atErr := AtLeast(c.version, c.floor)
		if (err == nil) != c.ok || doctor != c.ok || atErr != nil {
			t.Errorf("loupe %s against %s: probe gave %v, doctor's rule %v, %v; want ok %v", c.version, c.floor, err, doctor, atErr, c.ok)
		}
	}
}

func TestProbeWithNoLoupeIsAnAnswer(t *testing.T) {
	standin.Only(t)
	if got, err := (Client{Run: proc.OS{}}).Probe(context.Background()); got != "" || err != nil {
		t.Errorf("Probe = %q, %v", got, err)
	}
	if got := NeedsLoupe("/gadfly:gadfly-review-pr"); got != "/gadfly:gadfly-review-pr needs loupe 0.26.0 or later on PATH — install it with `curl -fsSL https://secondshift-labs.github.io/loupe/install.sh | sh`, or pass --review-cmd <cmd> naming a review command that writes no loupe runs" {
		t.Errorf("NeedsLoupe = %q", got)
	}
}

func TestListAndShowReadARunAndRefuseEachBrokenAnswer(t *testing.T) {
	d := standin.New(t)
	d.Add("loupe",
		standin.Answer{When: []string{"list"}, Stdout: `{"loupe":1,"ok":true,"runs":[{"ref":"acme/widget#7@1","state":"published","round":1}]}`},
		standin.Answer{When: []string{"show", "--run", "acme/widget#7@1"}, Stdout: `{"loupe":1,"headSha":"abc"}`},
		standin.Answer{When: []string{"show", "--run", "refused"}, Stdout: `{"loupe":1,"ok":false,"error":{"message":"no such run","fix":"loupe list"}}`, Status: 1},
		standin.Answer{When: []string{"show", "--run", "bare"}, Stdout: `{"loupe":1,"ok":false}`, Status: 1},
		standin.Answer{When: []string{"show", "--run", "old"}, Stdout: `{"runs":[]}`},
		standin.Answer{When: []string{"show", "--run", "garbled"}, Stdout: "Usage: loupe show"},
		standin.Answer{When: []string{"show", "--run", "silent"}, Stderr: "loupe: store is locked\n", Status: 2},
	)
	c := Client{Run: proc.OS{}}
	ctx := context.Background()

	var list struct {
		Runs []struct {
			Ref   string `json:"ref"`
			State string `json:"state"`
			Round int    `json:"round"`
		} `json:"runs"`
	}
	if err := c.List(ctx, &list); err != nil || len(list.Runs) != 1 || list.Runs[0].Ref != "acme/widget#7@1" || list.Runs[0].Round != 1 {
		t.Errorf("List = %+v, %v", list, err)
	}
	var run struct {
		Head string `json:"headSha"`
	}
	if err := c.Show(ctx, "acme/widget#7@1", &run); err != nil || run.Head != "abc" {
		t.Errorf("Show = %+v, %v", run, err)
	}
	for ref, want := range map[string]string{
		"refused": "loupe show --run refused refused: no such run — fix: loupe list",
		"bare":    `loupe show --run bare refused: {"loupe":1,"ok":false} — fix: see loupe --help`,
		"old":     `the loupe on PATH is not v1 (its result carries no "loupe": 1) — put the v1 binary first on PATH`,
		"garbled": "loupe show --run garbled returned unparseable JSON: ",
		"silent":  "loupe show --run silent failed: loupe: store is locked",
	} {
		if err := c.Show(ctx, ref, &run); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("Show(%s): %v, want %q", ref, err, want)
		}
	}
	if calls := d.Calls("loupe"); !reflect.DeepEqual(calls[:2], [][]string{{"list", "--json"}, {"show", "--run", "acme/widget#7@1", "--json"}}) {
		t.Errorf("calls = %q", calls)
	}
}
