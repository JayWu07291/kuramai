package main

import (
	"slices"
	"testing"
)

func TestParseUpgradeArgs(t *testing.T) {
	opts, err := parseUpgradeArgs([]string{"v1.2.3-beta.1", "--lang", "zh", "--dry-run"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.version != "v1.2.3-beta.1" || opts.lang != "zh" || !opts.dryRun {
		t.Fatalf("unexpected opts: %+v", opts)
	}
	if _, err := parseUpgradeArgs([]string{"1.2.3"}); err == nil {
		t.Error("missing v prefix should fail")
	}
	if _, err := parseUpgradeArgs([]string{"v1.0.0", "--lang=fr"}); err == nil {
		t.Error("invalid lang should fail")
	}
}

func TestBuildUpgradePlan(t *testing.T) {
	plan := buildUpgradePlan(upgradeOptions{version: "v1.0.0", lang: "en"})
	if len(plan) != 5 {
		t.Fatalf("plan len = %d, want 5", len(plan))
	}
	if !slices.Equal(plan[0].args, []string{"get", "github.com/egoist/mygo@v1.0.0"}) {
		t.Errorf("step 0 args = %v", plan[0].args)
	}
	if !slices.Equal(plan[1].args, []string{"get", "-tool", "github.com/egoist/mygo/cmd/mygo@v1.0.0"}) {
		t.Errorf("step 1 args = %v", plan[1].args)
	}
}
