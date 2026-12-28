// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech

package portal

// The rows of the portal's tables, and how what the portal holds in memory
// becomes rows and comes back.
//
// Each type here is one table: its fields are the table's columns, named by
// their json tags, in the migration's own order. Rows travel to the server
// as one JSON array for each statement, which the server turns into rows
// itself (jsonb_populate_recordset), and come back as one JSON object for
// each row (to_jsonb). So a report with thousands of updates is a handful of
// statements, not thousands, and no value is ever part of the SQL text.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SkYn3t-Lab/patchbreech/internal/environ"
	"github.com/SkYn3t-Lab/patchbreech/internal/model"
	"github.com/SkYn3t-Lab/patchbreech/internal/postgres"
	"github.com/SkYn3t-Lab/patchbreech/internal/support"
	"github.com/SkYn3t-Lab/patchbreech/internal/text"
)

type rowPortal struct {
	One       bool   `json:"one"`
	AdminHash string `json:"admin_hash"`
	Seeded    bool   `json:"seeded"`
}

type rowSetting struct {
	Name   string  `json:"name"`
	Number *int    `json:"number"`
	Words  *string `json:"words"`
}

type rowSoftwareRule struct {
	Seq     int    `json:"seq"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
	Must    string `json:"must"`
	Version string `json:"version"`
	Tag     string `json:"tag"`
}

type rowHold struct {
	Seq          int        `json:"seq"`
	ID           string     `json:"id"`
	Pattern      string     `json:"pattern"`
	Tag          string     `json:"tag"`
	Device       string     `json:"device"`
	Why          string     `json:"why"`
	MadeBy       string     `json:"made_by"`
	Made         *time.Time `json:"made"`
	LimitName    string     `json:"limit_name"`
	LimitDevice  string     `json:"limit_device"`
	LimitVersion string     `json:"limit_version"`
	Review       *time.Time `json:"review"`
}

type rowSeededTag struct {
	Seq  int    `json:"seq"`
	Name string `json:"name"`
}

type rowEnrollToken struct {
	Seq     int        `json:"seq"`
	Hash    string     `json:"hash"`
	Expires *time.Time `json:"expires"`
	Uses    int        `json:"uses"`
	Used    int        `json:"used"`
	Tags    []string   `json:"tags"`
	Label   string     `json:"label"`
	MadeBy  string     `json:"made_by"`
}

type rowTag struct {
	Name         string `json:"name"`
	Dynamic      bool   `json:"dynamic"`
	RuleOS       string `json:"rule_os"`
	RuleArch     string `json:"rule_arch"`
	RuleName     string `json:"rule_name"`
	RuleProvider string `json:"rule_provider"`
	RuleSecurity bool   `json:"rule_security"`
	RulePending  bool   `json:"rule_pending"`
	RuleReboot   bool   `json:"rule_reboot"`
	RuleClean    bool   `json:"rule_clean"`
	RuleImpact   string `json:"rule_impact"`

	Importance    string `json:"importance"`
	DaysExploited int    `json:"days_exploited"`
	DaysCritical  int    `json:"days_critical"`
	DaysHigh      int    `json:"days_high"`
	DaysMedium    int    `json:"days_medium"`
	DaysLow       int    `json:"days_low"`

	Expected []string `json:"expected"`
}

type rowRole struct {
	Name   string          `json:"name"`
	About  string          `json:"about"`
	Grants json.RawMessage `json:"grants"`
}

func rowOfRole(r *Role) rowRole { return rowRole{r.Name, r.About, jsonOf(r.Grants, "{}")} }

func roleFromRow(r rowRole) *Role {
	role := &Role{Name: r.Name, About: r.About}
	json.Unmarshal(r.Grants, &role.Grants)
	return role
}

type rowAccount struct {
	Name            string     `json:"name"`
	Role            string     `json:"role"`
	Email           string     `json:"email"`
	Salt            string     `json:"salt"`
	Hash            string     `json:"hash"`
	Rounds          int        `json:"rounds"`
	Disabled        bool       `json:"disabled"`
	SecondFactor    bool       `json:"second_factor"`
	SecondFactorKey string     `json:"second_factor_key"`
	LastStep        uint64     `json:"last_step"`
	Created         *time.Time `json:"created"`
	Display         string     `json:"display"`
	Theme           string     `json:"theme"`
	Palette         string     `json:"palette"`
	PictureSet      *time.Time `json:"picture_set"`
	// These four were added by a later schema step, so they stand last.
	Alerts        bool       `json:"alerts"`
	AlertsBase    string     `json:"alerts_base"`
	AlertsTold    *time.Time `json:"alerts_told"`
	AlertsProblem string     `json:"alerts_problem"`
}

type rowWebhook struct {
	Seq     int             `json:"seq"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	File    string          `json:"file"`
	Form    string          `json:"form"`
	Events  []string        `json:"events"`
	Off     bool            `json:"off"`
	Base    string          `json:"base"`
	MadeBy  string          `json:"made_by"`
	Made    *time.Time      `json:"made"`
	Waiting json.RawMessage `json:"waiting"`
	Failed  int             `json:"failed"`
	Next    *time.Time      `json:"next_try"`
	Last    *time.Time      `json:"last_call"`
	Said    string          `json:"last_said"`
}

type rowProvider struct {
	Seq      int    `json:"seq"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Off      bool   `json:"off"`
	Issuer   string `json:"issuer"`
	Client   string `json:"client"`
	Secret   string `json:"secret"`
	Metadata string `json:"metadata"`

	CreateAccounts bool   `json:"create_accounts"`
	GroupsClaim    string `json:"groups_claim"`
	GroupRoles     string `json:"group_roles"`
	GroupAdmins    bool   `json:"group_admins"`
	SignOut        bool   `json:"sign_out"`
}

type rowGoal struct {
	Seq    int        `json:"seq"`
	ID     string     `json:"id"`
	Name   string     `json:"name"`
	What   string     `json:"what"`
	Tag    string     `json:"tag"`
	Due    string     `json:"due"`
	MadeBy string     `json:"made_by"`
	Made   *time.Time `json:"made"`
}

type rowProvisioner struct {
	Seq      int        `json:"seq"`
	Provider string     `json:"provider"`
	Hash     string     `json:"hash"`
	Role     string     `json:"role"`
	Most     string     `json:"most"`
	SaysRole bool       `json:"says_role"`
	MadeBy   string     `json:"made_by"`
	Made     *time.Time `json:"made"`
}

type rowAccountGiven struct {
	Account  string     `json:"account"`
	Provider string     `json:"provider"`
	ID       string     `json:"id"`
	External string     `json:"external"`
	UserName string     `json:"user_name"`
	Changed  *time.Time `json:"changed"`
}

type rowAccountSSO struct {
	Account  string `json:"account"`
	Seq      int    `json:"seq"`
	Provider string `json:"provider"`
	Issuer   string `json:"issuer"`
	Subject  string `json:"subject"`
	Made     bool   `json:"made"`
}

type rowAPIKey struct {
	Account  string          `json:"account"`
	Seq      int             `json:"seq"`
	ID       string          `json:"id"`
	Hash     string          `json:"hash"`
	Label    string          `json:"label"`
	About    string          `json:"about"`
	Created  *time.Time      `json:"created"`
	LastUsed *time.Time      `json:"last_used"`
	Scope    json.RawMessage `json:"scope"`
}

type rowSavedView struct {
	Account string `json:"account"`
	Seq     int    `json:"seq"`
	Name    string `json:"name"`
	Page    string `json:"page"`
	Query   string `json:"query"`
	Shared  bool   `json:"shared"`
}

type rowReport struct {
	Account  string     `json:"account"`
	Seq      int        `json:"seq"`
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Page     string     `json:"page"`
	Query    string     `json:"query"`
	Every    string     `json:"every"`
	Weekday  int        `json:"weekday"`
	Monthday int        `json:"monthday"`
	Hour     int        `json:"hour"`
	Keep     int        `json:"keep"`
	Off      bool       `json:"off"`
	Created  *time.Time `json:"created"`
	LastRun  *time.Time `json:"last_run"`
	Problem  string     `json:"problem"`
	// These four were added by a later schema step, so they stand last.
	Mail        bool       `json:"mail"`
	Base        string     `json:"base"`
	Mailed      *time.Time `json:"mailed"`
	MailProblem string     `json:"mail_problem"`
	Attach      bool       `json:"attach"`
}

type rowSession struct {
	Hash    string     `json:"hash"`
	CSRF    string     `json:"csrf"`
	Expires *time.Time `json:"expires"`
	Account *string    `json:"account"`
	Opened  *time.Time `json:"opened"`
	Address string     `json:"address"`
	Through string     `json:"through"`
	Browser string     `json:"browser"`
}

type rowDevice struct {
	ID              string          `json:"id"`
	SecretHash      string          `json:"secret_hash"`
	Name            string          `json:"name"`
	Enrolled        *time.Time      `json:"enrolled"`
	LastSeen        *time.Time      `json:"last_seen"`
	Revoked         bool            `json:"revoked"`
	Parent          *string         `json:"parent"`
	ManualTags      []string        `json:"manual_tags"`
	CanRoot         bool            `json:"can_root"`
	CanScripts      bool            `json:"can_scripts"`
	CanReboot       bool            `json:"can_reboot"`
	LastPoll        *time.Time      `json:"last_poll"`
	Packages        int             `json:"packages"`
	Reported        bool            `json:"reported"`
	Hostname        string          `json:"hostname"`
	OS              string          `json:"os"`
	Arch            string          `json:"arch"`
	Agent           string          `json:"agent"`
	RebootRequired  bool            `json:"reboot_required"`
	IntervalSeconds int             `json:"interval_seconds"`
	Providers       []string        `json:"providers"`
	ScanErrors      json.RawMessage `json:"scan_errors"`
	InsideNote      *string         `json:"inside_note"`
	// Ended was added by a later schema step, so it stands last.
	Ended *time.Time `json:"ended"`
	// And so was this, by a later one still.
	UncheckedSince *time.Time `json:"unchecked_since"`
}

type rowUpdate struct {
	DeviceID    string     `json:"device_id"`
	Seq         int        `json:"seq"`
	Provider    string     `json:"provider"`
	Name        string     `json:"name"`
	Installed   string     `json:"installed"`
	Available   string     `json:"available"`
	SecurityFix bool       `json:"security_fix"`
	CVEs        []string   `json:"cves"`
	Severity    string     `json:"severity"`
	Blocked     string     `json:"blocked"`
	FirstSeen   *time.Time `json:"first_seen"`
	Restart     string     `json:"restart"`
	Takes       string     `json:"takes"`
	Unfinished  bool       `json:"unfinished"`
}

// update is the row as the update a device reported.
func (u rowUpdate) update() model.Update {
	return model.Update{Provider: u.Provider, Name: u.Name, Current: u.Installed, Target: u.Available, Security: u.SecurityFix, CVEs: orNone(u.CVEs), Severity: u.Severity, Blocked: u.Blocked, Restart: u.Restart, Unfinished: u.Unfinished}
}

type rowAsset struct {
	DeviceID      string     `json:"device_id"`
	Maker         string     `json:"maker"`
	Model         string     `json:"model"`
	SerialNumber  string     `json:"serial_number"`
	Firmware      string     `json:"firmware"`
	Hypervisor    string     `json:"hypervisor"`
	SystemName    string     `json:"system_name"`
	SystemID      string     `json:"system_id"`
	SystemVersion string     `json:"system_version"`
	Kernel        string     `json:"kernel"`
	CPU           string     `json:"cpu"`
	Cores         int        `json:"cores"`
	MemoryMB      int        `json:"memory_mb"`
	Booted        *time.Time `json:"booted"`
}

type rowDisk struct {
	DeviceID string `json:"device_id"`
	Seq      int    `json:"seq"`
	Name     string `json:"name"`
	GB       int    `json:"gb"`
}

type rowNet struct {
	DeviceID  string   `json:"device_id"`
	Seq       int      `json:"seq"`
	Name      string   `json:"name"`
	MAC       string   `json:"mac"`
	Addresses []string `json:"addresses"`
}

type rowGuest struct {
	DeviceID string   `json:"device_id"`
	Seq      int      `json:"seq"`
	Name     string   `json:"name"`
	MACs     []string `json:"macs"`
}

type rowSoftware struct {
	DeviceID string `json:"device_id"`
	Seq      int    `json:"seq"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	NoSource bool   `json:"no_source"`
	// Source is left out where there is none, so that a list without any is
	// written as it was before the column.
	Source string `json:"source,omitempty"`
}

type rowContainer struct {
	DeviceID      string     `json:"device_id"`
	Seq           int        `json:"seq"`
	Name          string     `json:"name"`
	ContainerID   string     `json:"container_id"`
	Image         string     `json:"image"`
	ImageID       string     `json:"image_id"`
	SystemName    string     `json:"system_name"`
	SystemID      string     `json:"system_id"`
	SystemVersion string     `json:"system_version"`
	State         string     `json:"state"`
	Note          string     `json:"note"`
	ReadAt        *time.Time `json:"read_at"`
	LeftOut       int        `json:"left_out"`
	LateAt        *time.Time `json:"late_at"`
	LateNote      string     `json:"late_note"`
	PatchedAt     *time.Time `json:"patched_at"`
	PatchLostAt   *time.Time `json:"patch_lost_at"`
}

type rowContainerUpdate struct {
	DeviceID    string   `json:"device_id"`
	Container   int      `json:"container"`
	Seq         int      `json:"seq"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Installed   string   `json:"installed"`
	Available   string   `json:"available"`
	SecurityFix bool     `json:"security_fix"`
	CVEs        []string `json:"cves"`
	Severity    string   `json:"severity"`
}

type rowContainerPackage struct {
	DeviceID  string `json:"device_id"`
	Container int    `json:"container"`
	Seq       int    `json:"seq"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Version   string `json:"version"`
}

type rowScript struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Shell   string     `json:"shell"`
	Body    string     `json:"body"`
	Updated *time.Time `json:"updated"`
	// Added by a later schema step, so it stands last.
	ChangedBy string `json:"changed_by"`
}

type rowJob struct {
	ID                string          `json:"id"`
	Title             string          `json:"title"`
	Description       string          `json:"description"`
	Devices           []string        `json:"devices"`
	Tags              []string        `json:"tags"`
	TagsAll           bool            `json:"tags_all"`
	ExcludeDevices    []string        `json:"exclude_devices"`
	ExcludeTags       []string        `json:"exclude_tags"`
	OnlyTags          []string        `json:"only_tags"`
	ActionsBefore     json.RawMessage `json:"actions_before"`
	ActionsAfter      json.RawMessage `json:"actions_after"`
	ChooseMode        string          `json:"choose_mode"`
	ChooseKinds       []string        `json:"choose_kinds"`
	ChooseMatch       string          `json:"choose_match"`
	ChooseItems       json.RawMessage `json:"choose_items"`
	ChooseNarrow      string          `json:"choose_narrow"`
	ChooseExclude     []string        `json:"choose_exclude"`
	ChooseYoung       []string        `json:"choose_young"`
	Timing            string          `json:"timing"`
	RunAt             *time.Time      `json:"run_at"`
	Cron              string          `json:"cron"`
	WindowMinutes     int             `json:"window_minutes"`
	Rollout           string          `json:"rollout"`
	Reboot            string          `json:"reboot"`
	ContinueOnFailure bool            `json:"continue_on_failure"`
	Retries           int             `json:"retries"`
	RetryDelay        int             `json:"retry_delay"`
	IsPolicy          bool            `json:"is_policy"`
	MinAgeDays        int             `json:"min_age_days"`
	Approve           bool            `json:"approve"`
	Awaiting          *time.Time      `json:"awaiting"`
	Enabled           bool            `json:"enabled"`
	Created           *time.Time      `json:"created"`
	LastRun           *time.Time      `json:"last_run"`
	TimesRun          int             `json:"times_run"`
	// These two were added by a later schema step, so they stand last.
	Trouble      string          `json:"trouble"`
	TroubleSince *time.Time      `json:"trouble_since"`
	OrderTags    []string        `json:"order_tags"`
	MadeBy       string          `json:"made_by"`
	Changed      *time.Time      `json:"changed"`
	AskedBy      string          `json:"asked_by"`
	Approved     string          `json:"approved"`
	ApprovedBy   string          `json:"approved_by"`
	StepFirst    int             `json:"step_first"`
	StepShare    int             `json:"step_share"`
	StepWait     int             `json:"step_wait"`
	AfterJob     string          `json:"after_job"`
	AfterPercent int             `json:"after_percent"`
	TakeUntil    *time.Time      `json:"take_until"`
	Spread       bool            `json:"spread"`
	AheadHours   int             `json:"ahead_hours"`
	WarnMinutes  int             `json:"warn_minutes"`
	Defers       int             `json:"defers"`
	ChooseMost   int             `json:"choose_most"`
	TellAccounts []string        `json:"tell_accounts"`
	TellWebhooks []string        `json:"tell_webhooks"`
	TellBase     string          `json:"tell_base"`
	Outbox       json.RawMessage `json:"outbox"`
	TellProblem  string          `json:"tell_problem"`
	CoOwners     []string        `json:"co_owners"`
}

type rowRun struct {
	ID                string     `json:"id"`
	JobID             string     `json:"job_id"`
	JobTitle          string     `json:"job_title"`
	DeviceID          string     `json:"device_id"`
	Target            string     `json:"target"`
	Created           *time.Time `json:"created"`
	NotAfter          *time.Time `json:"not_after"`
	Started           *time.Time `json:"started"`
	Finished          *time.Time `json:"finished"`
	State             string     `json:"state"`
	Launch            string     `json:"launch"`
	Wave              int        `json:"wave"`
	WindowSeconds     int        `json:"window_seconds"`
	ContinueOnFailure bool       `json:"continue_on_failure"`
	Retries           int        `json:"retries"`
	RetryDelay        int        `json:"retry_delay"`
	AfterRuns         []string   `json:"after_runs"`
	CheckID           string     `json:"check_id"`
	NotBefore         *time.Time `json:"not_before"`
	WarnMinutes       int        `json:"warn_minutes"`
	Defers            int        `json:"defers"`
}

type rowRunStep struct {
	RunID      string          `json:"run_id"`
	Seq        int             `json:"seq"`
	Kind       string          `json:"kind"`
	Name       string          `json:"name"`
	Shell      string          `json:"shell"`
	Body       string          `json:"body"`
	Choose     json.RawMessage `json:"choose"`
	IfRequired bool            `json:"if_required"`

	RepairShell string `json:"repair_shell"`
	Repair      string `json:"repair"`
}

type rowPackageCheck struct {
	Seq     int        `json:"seq"`
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Package string     `json:"package"`
	Tag     string     `json:"tag"`
	Device  string     `json:"device"`
	Script  string     `json:"script"`
	Repair  string     `json:"repair"`
	MadeBy  string     `json:"made_by"`
	Made    *time.Time `json:"made"`
}

type rowProgram struct {
	Seq        int             `json:"seq"`
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Tag        string          `json:"tag"`
	Device     string          `json:"device"`
	Definition json.RawMessage `json:"definition"`
	MadeBy     string          `json:"made_by"`
	Made       *time.Time      `json:"made"`
}

type rowCheckState struct {
	DeviceID string     `json:"device_id"`
	CheckID  string     `json:"check_id"`
	Name     string     `json:"name"`
	Found    string     `json:"found"`
	State    string     `json:"state"`
	Since    *time.Time `json:"since"`
	Output   string     `json:"output"`
	RunID    string     `json:"run_id"`
}

type rowRunResult struct {
	RunID      string `json:"run_id"`
	Seq        int    `json:"seq"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	ExitStatus int    `json:"exit_status"`
	Output     string `json:"output"`
}

type rowRunResultItem struct {
	RunID       string `json:"run_id"`
	Result      int    `json:"result"`
	Seq         int    `json:"seq"`
	Provider    string `json:"provider"`
	Name        string `json:"name"`
	FromVersion string `json:"from_version"`
	ToVersion   string `json:"to_version"`
	Status      string `json:"status"`
	Detail      string `json:"detail"`
}

type rowEvent struct {
	Happened *time.Time `json:"happened"`
	Who      string     `json:"who"`
	What     string     `json:"what"`
}

// pgColumnCache remembers the columns of each row type.
var pgColumnCache sync.Map

// pgColumnsOf is the columns of a row type: the json tags of its fields.
func pgColumnsOf(t reflect.Type) []string {
	if c, ok := pgColumnCache.Load(t); ok {
		return c.([]string)
	}
	cols := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		cols = append(cols, name)
	}
	pgColumnCache.Store(t, cols)
	return cols
}

// stamp is a moment as a column holds it: nothing for the moment that was
// never set, and nothing for one outside the years a timestamp can hold,
// which only a machine with a broken clock would send. PostgreSQL keeps
// microseconds, so anything finer is dropped here and not rounded there.
func stamp(t time.Time) *time.Time {
	if y := t.UTC().Year(); t.IsZero() || y < 1 || y > 9999 {
		return nil
	}
	t = t.UTC().Truncate(time.Microsecond)
	return &t
}

// moment is what a column held, as the portal holds a moment: in this
// machine's own time zone, as the clock gives it, because that is the zone
// pages show a time in and a schedule is worked out in.
func moment(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.Local()
}

// orEmpty is a list as a column holds it: never missing, so that the column
// can be declared NOT NULL. orNone is the way back: a list with nothing in
// it is no list, as it is in a record that was never stored.
func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func orNone(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

// jsonOf is a small value for a jsonb column. empty is what to store for a
// value that holds nothing, where the column may not be NULL.
func jsonOf(v any, empty string) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return json.RawMessage(empty)
	}
	return b
}

// pgCleanJSON takes out of marshaled JSON the one thing PostgreSQL cannot
// hold in text: the character with code zero, which arrives here as the
// escape \u0000. Nothing a person or a package manager writes has one; a
// report that does is damaged or hostile, and must not be able to stop the
// portal from storing everything else in it.
func pgCleanJSON(b []byte) []byte {
	if !bytes.Contains(b, []byte(`\u0000`)) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' || i+1 >= len(b) {
			out = append(out, b[i])
			continue
		}
		if i+5 < len(b) && string(b[i+1:i+6]) == "u0000" {
			i += 5
			continue
		}
		// Any other escape is two bytes that belong together: copying both
		// keeps a backslash that was itself escaped from being read as the
		// start of the next escape.
		out = append(out, b[i], b[i+1])
		i++
	}
	return out
}

// pgText is one string as a text column can hold it.
func pgText(s string) string {
	if strings.IndexByte(s, 0) >= 0 {
		s = strings.ReplaceAll(s, "\x00", "")
	}
	return strings.ToValidUTF8(s, "�")
}

// pgPart is the rows of one statement for one table, ready to send.
type pgPart struct {
	table string
	cols  string
	body  json.RawMessage
	n     int
}

// pgPartOf makes rows ready for a table. It cannot fail for the row types
// of this file, which hold nothing JSON cannot carry; should one ever fail
// to marshal, the part says so when it is written.
func pgPartOf[T any](table string, rows []T) pgPart {
	p := pgPart{table: table, n: len(rows)}
	var zero T
	p.cols = strings.Join(pgColumnsOf(reflect.TypeOf(zero)), ", ")
	if len(rows) == 0 {
		p.body = json.RawMessage("[]")
		return p
	}
	b, err := json.Marshal(rows)
	if err != nil {
		p.n = -1
		p.body = json.RawMessage(err.Error())
		return p
	}
	p.body = pgCleanJSON(b)
	return p
}

// insert adds the part's rows to its table.
func (p pgPart) insert(ctx context.Context, q postgres.Querier) error {
	switch {
	case p.n == 0:
		return nil
	case p.n < 0:
		return fmt.Errorf("rows for the table %s could not be made ready: %s", p.table, p.body)
	}
	_, err := q.Exec(ctx, "INSERT INTO "+p.table+" ("+p.cols+") SELECT "+p.cols+" FROM jsonb_populate_recordset(null::"+p.table+", $1::jsonb)", p.body)
	if err != nil {
		return fmt.Errorf("writing to the table %s: %w", p.table, err)
	}
	return nil
}

// upsert adds the part's rows, or replaces the rows already there under
// the same key.
func (p pgPart) upsert(ctx context.Context, q postgres.Querier, key string) error {
	switch {
	case p.n == 0:
		return nil
	case p.n < 0:
		return fmt.Errorf("rows for the table %s could not be made ready: %s", p.table, p.body)
	}
	var set []string
	for _, c := range strings.Split(p.cols, ", ") {
		if c != key {
			set = append(set, c+" = EXCLUDED."+c)
		}
	}
	_, err := q.Exec(ctx, "INSERT INTO "+p.table+" ("+p.cols+") SELECT "+p.cols+" FROM jsonb_populate_recordset(null::"+p.table+", $1::jsonb) ON CONFLICT ("+key+") DO UPDATE SET "+strings.Join(set, ", "), p.body)
	if err != nil {
		return fmt.Errorf("writing to the table %s: %w", p.table, err)
	}
	return nil
}

// pgRead reads rows of one type. from is the table and whatever picks and
// orders its rows, as in "runs WHERE state = $1 ORDER BY id".
func pgRead[T any](ctx context.Context, q postgres.Querier, from string, args ...any) ([]T, error) {
	var zero T
	cols := strings.Join(pgColumnsOf(reflect.TypeOf(zero)), ", ")
	rows, err := q.Query(ctx, "SELECT to_jsonb(x) FROM (SELECT "+cols+" FROM "+from+") x", args...)
	if err != nil {
		table, _, _ := strings.Cut(from, " ")
		return nil, fmt.Errorf("reading the table %s: %w", table, err)
	}
	out := make([]T, 0, rows.Count())
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			table, _, _ := strings.Cut(from, " ")
			return nil, fmt.Errorf("a row of the table %s could not be read: %w", table, err)
		}
		out = append(out, v)
	}
	return out, nil
}

// pgSection is one part of a thing that is rewritten as a whole when it
// changes and left alone when it has not: the pending updates of a device,
// say. owner is the value of the column by that names whose it is.
type pgSection struct {
	key   string   // names the section among the sums
	by    string   // the column that names the owner
	owner string   // the owner
	clear []string // the tables whose rows of this owner go first
	parts []pgPart
	// of goes into the sum with the rows: what then goes by beside them.
	of string
	// then, when there is one, is done once the parts are written.
	then func(ctx context.Context, q postgres.Querier) error
}

// sum says what a section holds, so that one that has not changed since it
// was last written need not be written again.
func (s pgSection) sum() [32]byte {
	h := sha256.New()
	for _, p := range s.parts {
		h.Write([]byte(p.table))
		h.Write([]byte{0})
		h.Write(p.body)
		h.Write([]byte{0})
	}
	h.Write([]byte(s.of))
	var out [32]byte
	h.Sum(out[:0])
	return out
}

func (s pgSection) write(ctx context.Context, q postgres.Querier) error {
	for _, table := range s.clear {
		if _, err := q.Exec(ctx, "DELETE FROM "+table+" WHERE "+s.by+" = $1", pgText(s.owner)); err != nil {
			return fmt.Errorf("clearing the table %s: %w", table, err)
		}
	}
	for _, p := range s.parts {
		if err := p.insert(ctx, q); err != nil {
			return err
		}
	}
	if s.then != nil {
		return s.then(ctx, q)
	}
	return nil
}

// --- the portal itself ------------------------------------------------

// coreSection is the portal's own state as rows. The portal's row itself is
// not in it: that one is written in place.
func coreSection(c core) pgSection {
	var settings []rowSetting
	for _, d := range settingDefs {
		switch {
		case d.num != nil:
			if n := *d.num(&c.Settings); n != 0 {
				settings = append(settings, rowSetting{Name: d.Key, Number: &n})
			}
		case d.text != nil:
			if w := *d.text(&c.Settings); w != "" {
				settings = append(settings, rowSetting{Name: d.Key, Words: &w})
			}
		}
	}
	var seeded []rowSeededTag
	for i, name := range c.SeededTags {
		seeded = append(seeded, rowSeededTag{i, name})
	}
	var tokens []rowEnrollToken
	for i, t := range c.Tokens {
		tokens = append(tokens, rowEnrollToken{i, t.Hash, stamp(t.Expires), t.Uses, t.Used, append([]string{}, t.Tags...), t.Label, t.By})
	}
	var rules []rowSoftwareRule
	for i, r := range c.Rules {
		rules = append(rules, rowSoftwareRule{i, r.ID, r.Name, r.Kind, r.Pattern, r.Must, r.Version, r.Tag})
	}
	var providers []rowProvider
	for i, v := range c.Providers {
		providers = append(providers, rowProvider{i, v.ID, v.Name, v.Kind, v.Off, v.Issuer, v.Client, v.Secret, v.Metadata, v.Create, v.Claim, v.Table, v.Admins, v.SignOut})
	}
	var holds []rowHold
	for i, h := range c.Holds {
		holds = append(holds, rowHold{i, h.ID, h.Pattern, h.Tag, h.Device, h.Why, h.By, stamp(h.Made), h.LimitName, h.LimitDevice, h.LimitVersion, stamp(h.Review)})
	}
	var checks []rowPackageCheck
	for i, k := range c.PackageChecks {
		checks = append(checks, rowPackageCheck{i, k.ID, k.Name, k.Package, k.Tag, k.Device, k.Script, k.Repair, k.By, stamp(k.Made)})
	}
	var programs []rowProgram
	for i, r := range c.Programs {
		programs = append(programs, rowProgram{i, r.ID, r.Name, r.Tag, r.Device, jsonOf(r.VendorProgram, "{}"), r.By, stamp(r.Made)})
	}
	var webhooks []rowWebhook
	for i, w := range c.Webhooks {
		webhooks = append(webhooks, rowWebhook{i, w.ID, w.Name, w.File, w.Form, append([]string{}, w.Events...), w.Off, w.Base, w.By, stamp(w.Made), jsonOf(w.Waiting, "[]"), w.Failed, stamp(w.Next), stamp(w.Last), w.Said})
	}
	var goals []rowGoal
	for i, g := range c.Goals {
		goals = append(goals, rowGoal{i, g.ID, g.Name, g.What, g.Tag, g.Due, g.By, stamp(g.Made)})
	}
	var provisioners []rowProvisioner
	for i, v := range c.Provisioners {
		provisioners = append(provisioners, rowProvisioner{i, v.Provider, v.Hash, v.Role, v.Most, v.SaysRole, v.By, stamp(v.Made)})
	}
	return pgSection{key: "core", clear: []string{"settings", "seeded_tags", "enroll_tokens", "software_rules", "sso_providers", "holds", "package_checks", "vendor_programs", "webhooks", "sso_provisioning", "goals"}, parts: []pgPart{
		pgPartOf("settings", settings), pgPartOf("seeded_tags", seeded), pgPartOf("enroll_tokens", tokens), pgPartOf("software_rules", rules), pgPartOf("sso_providers", providers), pgPartOf("holds", holds), pgPartOf("package_checks", checks), pgPartOf("vendor_programs", programs), pgPartOf("webhooks", webhooks), pgPartOf("sso_provisioning", provisioners), pgPartOf("goals", goals),
	}}
}

func coreOf(p rowPortal, settings []rowSetting, seeded []rowSeededTag, tokens []rowEnrollToken, rules []rowSoftwareRule, providers []rowProvider, holds []rowHold, checks []rowPackageCheck, programs []rowProgram, webhooks []rowWebhook, provisioners []rowProvisioner, goals []rowGoal) core {
	c := core{Admin: p.AdminHash, Seeded: p.Seeded}
	for _, r := range settings {
		for _, d := range settingDefs {
			if d.Key != r.Name {
				continue
			}
			if d.num != nil && r.Number != nil {
				*d.num(&c.Settings) = *r.Number
			}
			if d.text != nil && r.Words != nil {
				*d.text(&c.Settings) = *r.Words
			}
		}
	}
	for _, r := range seeded {
		c.SeededTags = append(c.SeededTags, r.Name)
	}
	for _, r := range rules {
		c.Rules = append(c.Rules, support.Rule{ID: r.ID, Name: r.Name, Kind: r.Kind, Pattern: r.Pattern, Must: r.Must, Version: r.Version, Tag: r.Tag})
	}
	for _, r := range providers {
		c.Providers = append(c.Providers, SSOProvider{ID: r.ID, Name: r.Name, Kind: r.Kind, Off: r.Off, Issuer: r.Issuer, Client: r.Client, Secret: r.Secret, Metadata: r.Metadata,
			Create: r.CreateAccounts, Claim: r.GroupsClaim, Table: r.GroupRoles, Admins: r.GroupAdmins, SignOut: r.SignOut})
	}
	for _, r := range holds {
		c.Holds = append(c.Holds, model.Hold{ID: r.ID, Pattern: r.Pattern, Tag: r.Tag, Device: r.Device, Why: r.Why, By: r.MadeBy, Made: moment(r.Made), Review: moment(r.Review),
			LimitName: r.LimitName, LimitDevice: r.LimitDevice, LimitVersion: r.LimitVersion})
	}
	for _, r := range checks {
		c.PackageChecks = append(c.PackageChecks, PackageCheck{ID: r.ID, Name: r.Name, Package: r.Package, Tag: r.Tag, Device: r.Device, Script: r.Script, Repair: r.Repair, By: r.MadeBy, Made: moment(r.Made)})
	}
	for _, r := range programs {
		one := ReleaseProgram{Tag: r.Tag, Device: r.Device, By: r.MadeBy, Made: moment(r.Made)}
		if json.Unmarshal(r.Definition, &one.VendorProgram) == nil {
			c.Programs = append(c.Programs, one)
		}
	}
	for _, r := range goals {
		c.Goals = append(c.Goals, Goal{ID: r.ID, Name: r.Name, What: r.What, Tag: r.Tag, Due: r.Due, By: r.MadeBy, Made: moment(r.Made)})
	}
	for _, r := range webhooks {
		w := Webhook{ID: r.ID, Name: r.Name, File: r.File, Form: r.Form, Events: r.Events, Off: r.Off, Base: r.Base, By: r.MadeBy, Made: moment(r.Made),
			Failed: r.Failed, Next: moment(r.Next), Last: moment(r.Last), Said: r.Said}
		json.Unmarshal(r.Waiting, &w.Waiting)
		c.Webhooks = append(c.Webhooks, w)
	}
	for _, r := range provisioners {
		c.Provisioners = append(c.Provisioners, Provisioner{Provider: r.Provider, Hash: r.Hash, Role: r.Role, Most: r.Most, SaysRole: r.SaysRole, By: r.MadeBy, Made: moment(r.Made)})
	}
	for _, r := range tokens {
		c.Tokens = append(c.Tokens, enrollToken{Hash: r.Hash, Expires: moment(r.Expires), Uses: r.Uses, Used: r.Used, Tags: r.Tags, Label: r.Label, By: r.MadeBy})
	}
	return c
}

// --- tags, scripts, jobs ----------------------------------------------

func rowOfTag(t *Tag) rowTag {
	r, d := t.Rule, t.Deadlines
	return rowTag{t.Name, t.Dynamic, r.OS, r.Arch, r.Name, r.Provider, r.Security, r.Pending, r.Reboot, r.Clean, r.Impact,
		t.Importance, d.Exploited, d.Critical, d.High, d.Medium, d.Low, orEmpty(t.Expected)}
}

func tagOf(r rowTag) *Tag {
	return &Tag{Name: r.Name, Dynamic: r.Dynamic, Rule: Rule{OS: r.RuleOS, Arch: r.RuleArch, Name: r.RuleName, Provider: r.RuleProvider,
		Security: r.RuleSecurity, Pending: r.RulePending, Reboot: r.RuleReboot, Clean: r.RuleClean, Impact: r.RuleImpact},
		Importance: r.Importance, Deadlines: Deadlines{r.DaysExploited, r.DaysCritical, r.DaysHigh, r.DaysMedium, r.DaysLow}, Expected: orNone(r.Expected)}
}

func rowOfScript(s *model.Script) rowScript {
	return rowScript{s.ID, s.Name, s.Shell, s.Body, stamp(s.Updated), s.By}
}

func scriptOf(r rowScript) *model.Script {
	return &model.Script{ID: r.ID, Name: r.Name, Shell: r.Shell, Body: r.Body, Updated: moment(r.Updated), By: r.ChangedBy}
}

func rowOfJob(j *Job) rowJob {
	s := j.Select
	return rowJob{
		ID: j.ID, Title: j.Title, Description: j.Description,
		Devices: orEmpty(j.Devices), Tags: orEmpty(j.Tags), TagsAll: j.TagsAll,
		ExcludeDevices: orEmpty(j.ExcludeDevices), ExcludeTags: orEmpty(j.ExcludeTags), OnlyTags: orEmpty(j.Within),
		ActionsBefore: jsonOf(j.Pre, "[]"), ActionsAfter: jsonOf(j.Post, "[]"),
		ChooseMode: s.Mode, ChooseKinds: orEmpty(s.Providers), ChooseMatch: s.Match, ChooseItems: jsonOf(s.Items, "[]"),
		ChooseNarrow: s.Only, ChooseExclude: orEmpty(s.Exclude), ChooseYoung: orEmpty(s.Young),
		Timing: j.When, RunAt: stamp(j.At), Cron: j.Cron, WindowMinutes: j.WindowMinutes,
		Rollout: j.Rollout, Reboot: j.Reboot, ContinueOnFailure: j.ContinueOnFailure, Retries: j.Retries, RetryDelay: j.RetryDelay,
		IsPolicy: j.Policy, MinAgeDays: j.MinAgeDays, Approve: j.Approve, Awaiting: stamp(j.Awaiting),
		Enabled: j.Enabled, Created: stamp(j.Created), LastRun: stamp(j.LastRun), TimesRun: j.Runs,
		Trouble: j.Trouble, TroubleSince: stamp(j.TroubleSince), OrderTags: orEmpty(j.Order),
		MadeBy: j.By, Changed: stamp(j.Changed), AskedBy: j.AskedBy, Approved: j.Approved, ApprovedBy: j.ApprovedBy,
		StepFirst: j.StepFirst, StepShare: j.StepShare, StepWait: j.StepWait, AfterJob: j.AfterJob, AfterPercent: j.AfterPercent,
		TakeUntil: stamp(j.Until), Spread: j.Spread, AheadHours: j.AheadHours, WarnMinutes: j.WarnMinutes, Defers: j.Defers, ChooseMost: s.Most,
		TellAccounts: orEmpty(j.TellAccounts), TellWebhooks: orEmpty(j.TellWebhooks), TellBase: j.TellBase, Outbox: jsonOf(j.Outbox, "[]"), TellProblem: j.TellProblem,
		CoOwners: orEmpty(j.CoOwners),
	}
}

func jobOf(r rowJob) (*Job, error) {
	j := &Job{
		ID: r.ID, Title: r.Title, Description: r.Description,
		Devices: orNone(r.Devices), Tags: orNone(r.Tags), TagsAll: r.TagsAll,
		ExcludeDevices: orNone(r.ExcludeDevices), ExcludeTags: orNone(r.ExcludeTags), Within: orNone(r.OnlyTags),
		Select: model.Selection{Mode: r.ChooseMode, Providers: orNone(r.ChooseKinds), Match: r.ChooseMatch,
			Only: r.ChooseNarrow, Exclude: orNone(r.ChooseExclude), Young: orNone(r.ChooseYoung), Most: r.ChooseMost},
		When: r.Timing, At: moment(r.RunAt), Cron: r.Cron, WindowMinutes: r.WindowMinutes,
		Rollout: r.Rollout, Reboot: r.Reboot, ContinueOnFailure: r.ContinueOnFailure, Retries: r.Retries, RetryDelay: r.RetryDelay,
		Policy: r.IsPolicy, MinAgeDays: r.MinAgeDays, Approve: r.Approve, Awaiting: moment(r.Awaiting),
		Enabled: r.Enabled, Created: moment(r.Created), LastRun: moment(r.LastRun), Runs: r.TimesRun,
		Trouble: r.Trouble, TroubleSince: moment(r.TroubleSince), Order: orNone(r.OrderTags),
		By: r.MadeBy, Changed: moment(r.Changed), AskedBy: r.AskedBy, Approved: r.Approved, ApprovedBy: r.ApprovedBy,
		StepFirst: r.StepFirst, StepShare: r.StepShare, StepWait: r.StepWait, AfterJob: r.AfterJob, AfterPercent: r.AfterPercent,
		Until: moment(r.TakeUntil), Spread: r.Spread, AheadHours: r.AheadHours, WarnMinutes: r.WarnMinutes, Defers: r.Defers,
		TellAccounts: orNone(r.TellAccounts), TellWebhooks: orNone(r.TellWebhooks), TellBase: r.TellBase, TellProblem: r.TellProblem, CoOwners: orNone(r.CoOwners),
	}
	for _, part := range []struct {
		raw  json.RawMessage
		into any
	}{{r.ActionsBefore, &j.Pre}, {r.ActionsAfter, &j.Post}, {r.ChooseItems, &j.Select.Items}, {r.Outbox, &j.Outbox}} {
		if len(part.raw) == 0 {
			continue
		}
		if err := json.Unmarshal(part.raw, part.into); err != nil {
			return nil, fmt.Errorf("the job %s: %w", r.ID, err)
		}
	}
	if len(j.Pre) == 0 {
		j.Pre = nil
	}
	if len(j.Post) == 0 {
		j.Post = nil
	}
	if len(j.Select.Items) == 0 {
		j.Select.Items = nil
	}
	if len(j.Outbox) == 0 {
		j.Outbox = nil
	}
	return j, nil
}

// --- runs ---------------------------------------------------------------

func rowOfRun(t *model.Task) rowRun {
	return rowRun{
		ID: t.ID, JobID: t.JobID, JobTitle: t.JobTitle, DeviceID: t.DeviceID, Target: t.Target,
		Created: stamp(t.Created), NotAfter: stamp(t.NotAfter), Started: stamp(t.Started), Finished: stamp(t.Finished),
		State: t.State, Launch: t.Run, Wave: t.Wave, WindowSeconds: t.Window, AfterRuns: orEmpty(t.After), CheckID: t.Check,
		ContinueOnFailure: t.ContinueOnFailure, Retries: t.Retries, RetryDelay: t.RetryDelay,
		NotBefore: stamp(t.NotBefore), WarnMinutes: t.Warn, Defers: t.Defers,
	}
}

// A run that was canceled before 0.55.0 is stored under the earlier
// spelling of that word, and is read as what it is called now.
func stateNow(state string) string {
	if state == environ.Earlier("canceled") {
		return "canceled"
	}
	return state
}

func runOf(r rowRun) *model.Task {
	return &model.Task{
		ID: r.ID, JobID: r.JobID, JobTitle: r.JobTitle, DeviceID: r.DeviceID, Target: r.Target,
		Created: moment(r.Created), NotAfter: moment(r.NotAfter), Started: moment(r.Started), Finished: moment(r.Finished),
		State: stateNow(r.State), Run: r.Launch, Wave: r.Wave, Window: r.WindowSeconds, After: orNone(r.AfterRuns), Check: r.CheckID,
		ContinueOnFailure: r.ContinueOnFailure, Retries: r.Retries, RetryDelay: r.RetryDelay,
		NotBefore: moment(r.NotBefore), Warn: r.WarnMinutes, Defers: r.Defers,
	}
}

// --- accounts and sessions --------------------------------------------

// accountSection is an account's keys, saved views and reports as rows. The account's own row is
// written in place, so that what hangs on it is not swept away with it.
func accountSection(a *Account) (rowAccount, pgSection) {
	row := rowAccount{
		Name: a.Name, Role: a.Role, Email: a.Email, Salt: a.Salt, Hash: a.Hash, Rounds: a.Rounds, Disabled: a.Disabled,
		SecondFactor: a.SecondFactor, SecondFactorKey: a.Key, LastStep: a.LastStep, Created: stamp(a.Created),
		Display: a.Display, Theme: a.Theme, Palette: a.Palette, PictureSet: stamp(a.Avatar),
		Alerts: a.Alerts, AlertsBase: a.AlertsBase, AlertsTold: stamp(a.AlertsTold), AlertsProblem: a.AlertsProblem,
	}
	var keys []rowAPIKey
	for i, k := range a.Keys {
		keys = append(keys, rowAPIKey{a.Name, i, k.ID, k.Hash, k.Label, k.About, stamp(k.Created), stamp(k.LastUsed), jsonOf(k.Scope, "{}")})
	}
	// The account's row is part of what the sum is of, so that a change to
	// it alone is seen.
	var views []rowSavedView
	for i, v := range a.Views {
		views = append(views, rowSavedView{a.Name, i, v.Name, v.Page, v.Query, v.Shared})
	}
	var reports []rowReport
	for i, r := range a.Reports {
		reports = append(reports, rowReport{a.Name, i, r.ID, r.Name, r.Page, r.Query, r.Every, r.Weekday, r.Day, r.Hour, r.Keep, r.Off, stamp(r.Created), stamp(r.Last), r.Problem, r.Mail, r.Base, stamp(r.Mailed), r.MailProblem, r.Attach})
	}
	var links []rowAccountSSO
	for i, l := range a.SSO {
		links = append(links, rowAccountSSO{a.Name, i, l.Provider, l.Issuer, l.Subject, l.Made})
	}
	var given []rowAccountGiven
	if g := a.Given; g != nil {
		given = append(given, rowAccountGiven{a.Name, g.Provider, g.ID, g.External, g.UserName, stamp(g.Changed)})
	}
	return row, pgSection{key: "a/" + a.Name, by: "account", owner: a.Name, clear: []string{"api_keys", "saved_views", "reports", "account_sso", "account_given"}, parts: []pgPart{
		pgPartOf("accounts", []rowAccount{row}), pgPartOf("api_keys", keys), pgPartOf("saved_views", views), pgPartOf("reports", reports), pgPartOf("account_sso", links), pgPartOf("account_given", given),
	}}
}

func accountOf(r rowAccount, keys []rowAPIKey, views []rowSavedView, reports []rowReport, links []rowAccountSSO, given []rowAccountGiven) *Account {
	a := &Account{
		Name: r.Name, Role: r.Role, Email: r.Email, Salt: r.Salt, Hash: r.Hash, Rounds: r.Rounds, Disabled: r.Disabled,
		SecondFactor: r.SecondFactor, Key: r.SecondFactorKey, LastStep: r.LastStep, Created: moment(r.Created),
		Display: r.Display, Theme: r.Theme, Palette: r.Palette, Avatar: moment(r.PictureSet),
		Alerts: r.Alerts, AlertsBase: r.AlertsBase, AlertsTold: moment(r.AlertsTold), AlertsProblem: r.AlertsProblem,
	}
	for _, k := range keys {
		key := APIKey{ID: k.ID, Hash: k.Hash, Label: k.Label, About: k.About, Created: moment(k.Created), LastUsed: moment(k.LastUsed)}
		// The scope is read as it was written: whole, by the type's own
		// reading. One that cannot be read is an empty scope, with which a
		// key does nothing, and never more than it was given.
		json.Unmarshal(k.Scope, &key.Scope)
		a.Keys = append(a.Keys, key)
	}
	for _, v := range views {
		a.Views = append(a.Views, View{Name: v.Name, Page: v.Page, Query: v.Query, Shared: v.Shared})
	}
	for _, l := range links {
		a.SSO = append(a.SSO, SSOLink{Provider: l.Provider, Issuer: l.Issuer, Subject: l.Subject, Made: l.Made})
	}
	for _, g := range given {
		a.Given = &Given{Provider: g.Provider, ID: g.ID, External: g.External, UserName: g.UserName, Changed: moment(g.Changed)}
	}
	for _, v := range reports {
		a.Reports = append(a.Reports, Scheduled{ID: v.ID, Name: v.Name, Page: v.Page, Query: v.Query, Every: v.Every, Weekday: v.Weekday, Day: v.Monthday,
			Hour: v.Hour, Keep: v.Keep, Off: v.Off, Created: moment(v.Created), Last: moment(v.LastRun), Problem: v.Problem,
			Mail: v.Mail, Base: v.Base, Mailed: moment(v.Mailed), MailProblem: v.MailProblem, Attach: v.Attach})
	}
	return a
}

func rowOfSession(hash string, s *session) rowSession {
	row := rowSession{Hash: hash, CSRF: s.CSRF, Expires: stamp(s.Expires), Opened: stamp(s.Opened), Address: s.From, Through: s.Through, Browser: s.Browser}
	if s.User != "" {
		user := s.User
		row.Account = &user
	}
	return row
}

func sessionOf(r rowSession) *session {
	s := &session{CSRF: r.CSRF, Expires: moment(r.Expires), Opened: moment(r.Opened), From: r.Address, Through: r.Through, Browser: r.Browser}
	if r.Account != nil {
		s.User = *r.Account
	}
	return s
}

// --- devices ------------------------------------------------------------

func rowOfDevice(d *Device) rowDevice {
	row := rowDevice{
		ID: d.ID, SecretHash: d.SecretHash, Name: text.Clip(d.Name, 255), Enrolled: stamp(d.Enrolled), LastSeen: stamp(d.LastSeen), Revoked: d.Revoked, Ended: stamp(d.Ended),
		ManualTags: orEmpty(d.ManualTags), CanRoot: d.Caps.Root, CanScripts: d.Caps.Scripts, CanReboot: d.Caps.Reboot,
		LastPoll: stamp(d.LastPoll), Packages: d.Packages, Providers: []string{}, UncheckedSince: stamp(d.UncheckedSince),
	}
	if d.Parent != "" {
		parent := d.Parent
		row.Parent = &parent
	}
	if r := d.Report; r != nil {
		row.Reported, row.Hostname, row.OS, row.Arch, row.Agent = true, r.Hostname, r.OS, r.Arch, r.Agent
		row.RebootRequired, row.IntervalSeconds, row.Providers = r.RebootRequired, r.Interval, orEmpty(r.Providers)
		if r.Errors != nil {
			row.ScanErrors = jsonOf(r.Errors, "{}")
		}
		if r.Inside != nil {
			note := r.Inside.Note
			row.InsideNote = &note
		}
	}
	return row
}

// deviceSections is everything of a device's latest report that has rows of
// its own: what is pending, the asset and the containers. Its software is a
// section too, made when a report brings it.
func deviceSections(d *Device) []pgSection {
	var updates []rowUpdate
	var asset []rowAsset
	var disks []rowDisk
	var nets []rowNet
	var guests []rowGuest
	var containers []rowContainer
	var late []rowContainerUpdate
	var packages []rowContainerPackage
	if r := d.Report; r != nil {
		for i, u := range r.Updates {
			// An index is on the vulnerabilities, and an index holds no
			// value of thousands of bytes; no name of one is near this long.
			cves := make([]string, len(u.CVEs))
			for k, cve := range u.CVEs {
				cves[k] = text.Clip(cve, 64)
			}
			row := rowUpdate{d.ID, i, text.Clip(u.Provider, 32), text.Clip(u.Name, 255), u.Current, u.Target, u.Security, cves, u.Severity, u.Blocked, nil, text.Clip(u.Restart, 16), takesWord(u), u.Unfinished}
			if at, ok := d.Seen[seenKey(u)]; ok && u.Target != "" {
				row.FirstSeen = stamp(at)
			}
			updates = append(updates, row)
		}
		if a := r.Asset; a != nil {
			asset = append(asset, rowAsset{d.ID, a.Maker, a.Model, text.Clip(a.Serial, 120), a.Firmware, a.Virtual, a.System, text.Clip(a.SystemID, 32), text.Clip(a.Version, 64), a.Kernel, a.CPU, a.Cores, a.MemoryMB, stamp(a.Booted)})
			for i, disk := range a.Disks {
				disks = append(disks, rowDisk{d.ID, i, disk.Name, disk.GB})
			}
			for i, n := range a.Nets {
				nets = append(nets, rowNet{d.ID, i, n.Name, text.Clip(n.MAC, 32), orEmpty(n.Addrs)})
			}
		}
		for i, g := range r.Guests {
			guests = append(guests, rowGuest{d.ID, i, g.Name, orEmpty(g.MACs)})
		}
		if in := r.Inside; in != nil {
			for i, c := range in.Containers {
				containers = append(containers, rowContainer{d.ID, i, c.Name, c.ID, c.Image, c.ImageID, c.System, c.SystemID, c.Version, c.State, c.Note, stamp(c.ReadAt), c.LeftOut, stamp(c.LateAt), c.LateNote, stamp(c.PatchedAt), stamp(c.PatchLostAt)})
				for k, u := range c.Late {
					late = append(late, rowContainerUpdate{d.ID, i, k, u.Provider, u.Name, u.Current, u.Target, u.Security, orEmpty(u.CVEs), u.Severity})
				}
				for k, p := range c.Packages {
					packages = append(packages, rowContainerPackage{d.ID, i, k, p.Kind, p.Name, p.Version})
				}
			}
		}
	}
	var states []rowCheckState
	for id, c := range d.PackageChecks {
		states = append(states, rowCheckState{d.ID, id, c.Name, c.Of, c.State, stamp(c.At), c.Output, c.Run})
	}
	sort.Slice(states, func(a, b int) bool { return states[a].CheckID < states[b].CheckID })
	section := func(name string, clear []string, parts ...pgPart) pgSection {
		return pgSection{key: "d/" + d.ID + "/" + name, by: "device_id", owner: d.ID, clear: clear, parts: parts}
	}
	all := []pgSection{
		section("updates", []string{"device_updates"}, pgPartOf("device_updates", updates)),
		section("asset", []string{"device_assets", "device_disks", "device_nets"}, pgPartOf("device_assets", asset), pgPartOf("device_disks", disks), pgPartOf("device_nets", nets)),
		section("package-checks", []string{"device_package_checks"}, pgPartOf("device_package_checks", states)),
		section("guests", []string{"device_guests"}, pgPartOf("device_guests", guests)),
		section("inside", []string{"device_containers"}, pgPartOf("device_containers", containers), pgPartOf("device_container_packages", packages), pgPartOf("device_container_updates", late)),
	}
	// A device whose list of pending updates has been let go has it in the
	// database already: that part is left as it is there.
	if d.Report != nil && d.Report.Listless {
		return all[1:]
	}
	if d.Report != nil {
		id, failed := d.ID, text.SortedKeys(d.Report.Errors)
		all[0].of = strings.Join(failed, "\n")
		all[0].then = func(ctx context.Context, q postgres.Querier) error { return keepFixes(ctx, q, id, failed) }
	}
	return all
}

func softwareSection(id string, software []model.Package) pgSection {
	// Each version of a package once: the database counts devices by it.
	software = distinctSoftware(software)
	rows := make([]rowSoftware, 0, len(software))
	for i, p := range software {
		rows = append(rows, rowSoftware{id, i, text.Clip(p.Kind, 32), text.Clip(p.Name, 255), p.Version, p.NoSource, text.Clip(p.Source, 255)})
	}
	return pgSection{key: "d/" + id + "/software", by: "device_id", owner: id, clear: []string{"device_software"}, parts: []pgPart{pgPartOf("device_software", rows)}}
}

// deviceOf puts a device back together from its row and the rows of its
// latest report.
func deviceOf(r rowDevice, updates []rowUpdate, asset *rowAsset, disks []rowDisk, nets []rowNet, guests []rowGuest, containers []rowContainer, packages []rowContainerPackage, late []rowContainerUpdate, states []rowCheckState) (*Device, error) {
	d := &Device{
		ID: r.ID, SecretHash: r.SecretHash, Name: r.Name, Enrolled: moment(r.Enrolled), LastSeen: moment(r.LastSeen), Revoked: r.Revoked, Ended: moment(r.Ended),
		ManualTags: orNone(r.ManualTags), Caps: model.Caps{Root: r.CanRoot, Scripts: r.CanScripts, Reboot: r.CanReboot},
		LastPoll: moment(r.LastPoll), Packages: r.Packages, UncheckedSince: moment(r.UncheckedSince),
	}
	if r.Parent != nil {
		d.Parent = *r.Parent
	}
	for _, c := range states {
		if d.PackageChecks == nil {
			d.PackageChecks = map[string]CheckState{}
		}
		d.PackageChecks[c.CheckID] = CheckState{Name: c.Name, Of: c.Found, State: c.State, At: moment(c.Since), Output: c.Output, Run: c.RunID}
	}
	if !r.Reported {
		return d, nil
	}
	rep := &model.Report{Hostname: r.Hostname, OS: r.OS, Arch: r.Arch, Agent: r.Agent, RebootRequired: r.RebootRequired, Interval: r.IntervalSeconds, Providers: orNone(r.Providers)}
	if len(r.ScanErrors) > 0 && string(r.ScanErrors) != "null" {
		if err := json.Unmarshal(r.ScanErrors, &rep.Errors); err != nil {
			return nil, fmt.Errorf("the device %s: %w", r.ID, err)
		}
	}
	for _, u := range updates {
		up := u.update()
		rep.Updates = append(rep.Updates, up)
		if u.FirstSeen != nil {
			if d.Seen == nil {
				d.Seen = map[string]time.Time{}
			}
			d.Seen[seenKey(up)] = moment(u.FirstSeen)
		}
	}
	d.Oldest = oldestOf(rep.Updates, d.Seen)
	if asset != nil {
		a := &model.Asset{Maker: asset.Maker, Model: asset.Model, Serial: asset.SerialNumber, Firmware: asset.Firmware, Virtual: asset.Hypervisor,
			System: asset.SystemName, SystemID: asset.SystemID, Version: asset.SystemVersion, Kernel: asset.Kernel, CPU: asset.CPU,
			Cores: asset.Cores, MemoryMB: asset.MemoryMB, Booted: moment(asset.Booted)}
		for _, disk := range disks {
			a.Disks = append(a.Disks, model.Disk{Name: disk.Name, GB: disk.GB})
		}
		for _, n := range nets {
			a.Nets = append(a.Nets, model.Net{Name: n.Name, MAC: n.MAC, Addrs: orNone(n.Addresses)})
		}
		rep.Asset = a
	}
	for _, g := range guests {
		rep.Guests = append(rep.Guests, model.GuestSeen{Name: g.Name, MACs: g.MACs})
	}
	if r.InsideNote != nil {
		in := &model.Inside{Note: *r.InsideNote}
		for _, c := range containers {
			in.Containers = append(in.Containers, model.InsideContainer{Name: c.Name, ID: c.ContainerID, Image: c.Image, ImageID: c.ImageID,
				System: c.SystemName, SystemID: c.SystemID, Version: c.SystemVersion, State: c.State, Note: c.Note, ReadAt: moment(c.ReadAt), LeftOut: c.LeftOut, LateAt: moment(c.LateAt), LateNote: c.LateNote,
				PatchedAt: moment(c.PatchedAt), PatchLostAt: moment(c.PatchLostAt)})
		}
		for _, u := range late {
			if u.Container < 0 || u.Container >= len(in.Containers) {
				return nil, fmt.Errorf("the device %s has an update for a container it has no row for", r.ID)
			}
			c := &in.Containers[u.Container]
			c.Late = append(c.Late, model.Update{Provider: u.Kind, Name: u.Name, Current: u.Installed, Target: u.Available, Security: u.SecurityFix, CVEs: orNone(u.CVEs), Severity: u.Severity})
		}
		for _, p := range packages {
			if p.Container < 0 || p.Container >= len(in.Containers) {
				return nil, fmt.Errorf("the device %s has a package for a container it has no row for", r.ID)
			}
			c := &in.Containers[p.Container]
			c.Packages = append(c.Packages, model.Package{Kind: p.Kind, Name: p.Name, Version: p.Version})
		}
		rep.Inside = in
	}
	rep.Sum = model.PendingSumOf(rep.Updates)
	d.Report = rep
	return d, nil
}

func rowOfEvent(e Event) rowEvent { return rowEvent{stamp(e.At), e.Who, e.What} }

func eventOf(r rowEvent) Event { return Event{moment(r.Happened), r.Who, r.What} }
