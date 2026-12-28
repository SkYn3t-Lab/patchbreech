// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkYn3t-Lab/patchbreech/docs"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
)

// The OpenAPI description names every route the API registers, each with the
// permission it is registered with, and no other; and the shapes it gives
// have the fields the program answers with.
func TestTheOpenAPIDescriptionIsTheAPI(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]struct {
			Permission string `json:"x-permission"`
			Level      string `json:"x-level"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(docs.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	described := map[string]string{}
	for path, methods := range doc.Paths {
		for method, op := range methods {
			described[strings.ToUpper(method)+" "+path] = op.Permission + ": " + op.Level
		}
	}
	p, err := OpenPortal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.webAPI(http.NewServeMux()) {
		want := e.Permission + ": " + e.Level
		if got, ok := described[e.Request]; !ok {
			t.Errorf("docs/openapi.json does not describe %s", e.Request)
		} else if got != want {
			t.Errorf("docs/openapi.json says %s needs %q, and it is registered with %q", e.Request, got, want)
		}
		delete(described, e.Request)
	}
	for request := range described {
		t.Errorf("docs/openapi.json describes %s, which the API does not serve", request)
	}

	for name, of := range map[string]any{"Device": apiDevice{}, "Update": apiUpdate{}, "Unfinished": apiUnfinished{}, "Asset": model.Asset{},
		"Package": model.Package{}, "Container": apiContainer{}, "ContainerHost": apiContainerHost{}, "LateInside": apiLateInside{}, "Job": apiJob{}, "Run": apiRun{},
		"StepResult": model.StepResult{}, "ItemResult": model.ItemResult{}, "Gap": apiGap{}, "PatchingTime": apiFixCell{}, "TagPlan": apiTagPlan{}, "Event": Event{}, "NewJob": apiJobIn{},
		"Tag": apiTag{}, "NewTag": apiTagIn{}, "DeviceTags": apiDeviceTags{}, "Tagged": apiTagged{}, "Token": apiToken{}, "Gone": apiGone{}, "Canceled": apiCanceled{},
		"Script": apiScript{}, "NewScript": apiScriptIn{}, "Hold": apiHold{}, "NewHold": apiHoldIn{}, "SoftwareRule": apiSoftwareRule{},
		"NewSoftwareRule": apiSoftwareRuleIn{}, "PackageCheck": apiCheck{}, "NewPackageCheck": apiCheckIn{}, "VendorRelease": apiProgram{},
		"NewVendorRelease": apiProgramIn{}, "Deleted": apiDeleted{}, "Ran": apiRan{}, "Setting": apiSetting{}, "SetSetting": apiSettingIn{},
		"MailTest": apiMailTest{}, "Log": apiLog{}, "Report": apiReport{}, "ReportMade": apiReportMade{}, "NewReport": apiReportIn{},
		"Account": apiAccount{}, "NewAccount": apiAccountIn{}, "SetValue": apiValueIn{}, "SetPassword": apiPasswordIn{}, "Role": apiRole{}, "NewRole": apiRoleIn{},
		"SignInProvider": apiProvider{}, "SignedOut": apiSignedOut{}, "Setup": setupDoc{}, "SetupRole": setupRole{}, "SetupTag": setupTag{}, "SetupScript": setupScript{}, "SetupHold": setupHold{},
		"SetupSoftwareRule": setupRule{}, "SetupPackageCheck": setupCheck{}, "SetupVendorRelease": setupProgram{}, "SetupStep": setupStep{}, "SetupJob": setupJob{},
		"SetupChange": setupChange{}, "SetupAnswer": setupAnswer{}} {
		var fields, given []string
		for _, f := range reflect.VisibleFields(reflect.TypeOf(of)) {
			if f.Anonymous {
				continue // its own fields follow, each by its name
			}
			tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			// A package's source stays between agent and portal: the API
			// empties it.
			if tag != "-" && !(name == "Package" && tag == "source") { // a field that stays in the program
				fields = append(fields, tag)
			}
		}
		for property := range doc.Components.Schemas[name].Properties {
			given = append(given, property)
		}
		slices.Sort(fields)
		slices.Sort(given)
		if !slices.Equal(fields, given) {
			t.Errorf("the shape %s has %v, and the program's has %v", name, given, fields)
		}
	}
}
