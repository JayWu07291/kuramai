package main

import (
	"reflect"
	"testing"
)

func TestParseShardSpec(t *testing.T) {
	t.Parallel()
	cases := []struct {
		spec    string
		wantIdx int
		wantTot int
		wantErr bool
	}{
		{spec: "", wantIdx: 1, wantTot: 1},
		{spec: "1/3", wantIdx: 1, wantTot: 3},
		{spec: "3/3", wantIdx: 3, wantTot: 3},
		{spec: "0/3", wantErr: true},
		{spec: "4/3", wantErr: true},
		{spec: "1/0", wantErr: true},
		{spec: "bad", wantErr: true},
	}
	for _, tc := range cases {
		idx, tot, err := parseShardSpec(tc.spec)
		if (err != nil) != tc.wantErr {
			t.Errorf("parseShardSpec(%q) err = %v, wantErr = %v", tc.spec, err, tc.wantErr)
			continue
		}
		if err == nil && (idx != tc.wantIdx || tot != tc.wantTot) {
			t.Errorf("parseShardSpec(%q) = (%d, %d), want (%d, %d)", tc.spec, idx, tot, tc.wantIdx, tc.wantTot)
		}
	}
}

func TestSelectShardAndPartitionWorkCoverAllTestsOnce(t *testing.T) {
	t.Parallel()
	names := []string{"TestD", "TestB", "TestA", "TestE", "TestC"}
	seen := map[string]int{}
	for idx := 1; idx <= 3; idx++ {
		shard := selectShard(names, idx, 3)
		buckets := partitionWork(shard, 2)
		for _, b := range buckets {
			for _, name := range b {
				seen[name]++
			}
		}
	}
	want := map[string]int{"TestA": 1, "TestB": 1, "TestC": 1, "TestD": 1, "TestE": 1}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("seen = %v, want %v", seen, want)
	}
}

func TestShardWorkerEnvKeepsGOTMPDIROutOfTestTempDirs(t *testing.T) {
	t.Parallel()
	environ := []string{"HOME=/root", "GOTMPDIR=/tmp"}
	cases := []struct {
		name       string
		tempDirEnv []string
		want       []string
	}{
		{name: "使用 /dev/shm", tempDirEnv: []string{"TMPDIR=/dev/shm/x", "GOTMPDIR=/tmp"}, want: []string{"HOME=/root", "TMPDIR=/dev/shm/x"}},
		{name: "沒有 /dev/shm 時不變", want: []string{"HOME=/root", "GOTMPDIR=/tmp"}},
	}
	for _, tc := range cases {
		if got := shardWorkerEnv(environ, tc.tempDirEnv); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s：得到 %v，要 %v", tc.name, got, tc.want)
		}
	}
}
