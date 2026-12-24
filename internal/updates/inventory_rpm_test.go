package updates

import (
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
)

// An RPM is reported with its epoch when it has one, in the form the rules
// on software read, and exactly as before when it has none. The lines are
// what rpm 4.16 printed for the inventory's query on Rocky Linux 9.4.
func TestInventoryReportsAnRpmsEpoch(t *testing.T) {
	// rpm-queryformat(7): %|TAG?{PRESENT}:{ABSENT}|
	if !strings.Contains(inventoryScript, `rpm -qa --qf 'pkg\trpm\t%{NAME}\t%|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\n'`) {
		t.Fatal("the inventory does not ask rpm for the epoch")
	}
	_, software := parseInventory("pkg\trpm\tbash\t5.1.8-9.el9\n" +
		"pkg\trpm\tdevice-mapper\t9:1.02.197-2.el9\n" +
		"pkg\trpm\tgpg-pubkey\t350d275d-6279464b\n" +
		"pkg\trpm\topenssl\t1:3.0.7-27.el9\n" +
		"pkg\trpm\tvim-minimal\t2:8.2.2637-20.el9_1\n")
	want := []model.Package{
		{Kind: "rpm", Name: "bash", Version: "5.1.8-9.el9"},
		{Kind: "rpm", Name: "device-mapper", Version: "9:1.02.197-2.el9"},
		{Kind: "rpm", Name: "gpg-pubkey", Version: "350d275d-6279464b"},
		{Kind: "rpm", Name: "openssl", Version: "1:3.0.7-27.el9"},
		{Kind: "rpm", Name: "vim-minimal", Version: "2:8.2.2637-20.el9_1"},
	}
	if len(software) != len(want) {
		t.Fatalf("the software is %+v", software)
	}
	for i, p := range software {
		if p != want[i] {
			t.Errorf("package %d is %+v, want %+v", i, p, want[i])
		}
	}

	// What that buys: a rule written with the epoch is now answered, and
	// one written without it is still refused with the reason, not guessed.
	for _, c := range []struct {
		installed, wanted string
		enough            bool
		why               string
	}{
		{"1:3.0.7-27.el9", "1:3.0.7", true, ""},
		{"1:3.0.7-27.el9", "1:3.2.0", false, ""},
		{"9:1.02.197-2.el9", "9:1.02.100", true, ""},
		{"1:3.0.7-27.el9", "3.2.0", false, "write the rule's version with its epoch, as in 1:3.2.0"},
		{"5.1.8-9.el9", "5.1", true, ""},
		{"5.1.8-9.el9", "5.2", false, ""},
	} {
		enough, why := support.IsAtLeast("rpm", c.installed, c.wanted)
		if enough != c.enough || (c.why == "") != (why == "") || !strings.Contains(why, c.why) {
			t.Errorf("%s against a rule for at least %s: %v, %q", c.installed, c.wanted, enough, why)
		}
	}
}
