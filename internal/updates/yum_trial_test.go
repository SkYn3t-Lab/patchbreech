// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package updates

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// What yum 3 printed on XCP-ng 8.3 for two updates, one of which brings five
// more with it; a name too long for its column stands alone on its line.
func TestYumSaysWhatAnUpdateBringsWithIt(t *testing.T) {
	raw, err := os.ReadFile("testdata/yum-assumeno-xcpng83.txt")
	if err != nil {
		t.Fatal(err)
	}
	m := &commands{}
	m.says = func(line string) (string, error) {
		if strings.HasPrefix(line, "yum update --assumeno") {
			return string(raw), errors.New("exit status 1")
		}
		return "", nil
	}
	names, err := yumProvider{m}.WouldInstall(context.Background(), []model.Update{{Name: "bash.x86_64"}, {Name: "device-mapper.x86_64"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bash.x86_64", "device-mapper-event-libs.x86_64", "lvm2-libs.x86_64", "lvm2"} {
		if !strings.Contains(" "+strings.Join(names, " ")+" ", " "+want+" ") {
			t.Errorf("%s is not among %q", want, names)
		}
	}
	if want := []string{"yum update --assumeno bash.x86_64 device-mapper.x86_64", "rm -f /tmp/yum_save_tx.2026-12-31.17-56.AkP3En.yumtx"}; !reflect.DeepEqual(m.ran, want) {
		t.Errorf("ran %q, want the saved transaction removed", m.ran)
	}

	m = &commands{says: func(string) (string, error) { return "No packages marked for update\n", nil }}
	if names, err := (yumProvider{m}).WouldInstall(context.Background(), []model.Update{{Name: "bash.x86_64"}}); err != nil || names != nil {
		t.Errorf("nothing to do gave %q, %v", names, err)
	}
}
