package main

import "encoding/json"

// Range is one advisory range. nil pointer means null (no bound).
type Range struct {
	Introduced *string `json:"introduced"`
	Fixed      *string `json:"fixed"`
}

// PackageVersion is a package at a version a deployment runs.
type PackageVersion struct {
	Package string `json:"package"`
	Version string `json:"version"`
}

// Deployment is the current state of one deployment.
type Deployment struct {
	DeploymentID string           `json:"deployment_id"`
	TeamID       string           `json:"team_id"`
	Criticality  int              `json:"criticality"`
	Windows      []int            `json:"windows"`
	Packages     []PackageVersion `json:"packages"`
	LastScanDay  *int             `json:"last_scan_day"`
}

// Advisory is a published advisory.
type Advisory struct {
	AdvisoryID   string  `json:"advisory_id"`
	Package      string  `json:"package"`
	Ranges       []Range `json:"ranges"`
	Severity     int     `json:"severity"`
	Likelihood   int     `json:"likelihood"`
	PublishedDay int     `json:"published_day"`
	ExploitedDay *int    `json:"exploited_day"`
}

// Exposure is one open deployment/advisory exposure.
type Exposure struct {
	DeploymentID string `json:"deployment_id"`
	AdvisoryID   string `json:"advisory_id"`
	Package      string `json:"package"`
	Version      string `json:"version"`
	OpenedDay    int    `json:"opened_day"`
	FixBy        int    `json:"fix_by"`
}

// Upgrade is one planned upgrade.
type Upgrade struct {
	DeploymentID string `json:"deployment_id"`
	Package      string `json:"package"`
	Version      string `json:"version"`
}

// Plan is a day's patch plan.
type Plan struct {
	Day      int       `json:"day"`
	Slots    int       `json:"slots"`
	Upgrades []Upgrade `json:"upgrades"`
}

// idempotencyRecord stores a completed idempotent response.
type idempotencyRecord struct {
	Caller       string          `json:"caller"`
	Key          string          `json:"key"`
	Path         string          `json:"path"`
	Body         string          `json:"body"`
	Status       int             `json:"status"`
	ResponseBody json.RawMessage `json:"response"`
}

// ---- snapshot / log payload types ----

type teamSnapshot struct {
	TeamID string `json:"team_id"`
	Token  string `json:"token"`
}

type releaseSnapshot struct {
	Package string `json:"package"`
	Version string `json:"version"`
	Day     int    `json:"day"`
}

type scanSnapshot struct {
	DeploymentID string           `json:"deployment_id"`
	Day          int              `json:"day"`
	Packages     []PackageVersion `json:"packages"`
}

type changeSnapshot struct {
	DeploymentID string `json:"deployment_id"`
	Day          int    `json:"day"`
	Criticality  *int   `json:"criticality"`
	Windows      []int  `json:"windows"`
}

type tokenSnapshot struct {
	Kind   string `json:"kind"` // "feed" | "scanner" | "team"
	TeamID string `json:"team_id"`
	Token  string `json:"token"`
	Day    int    `json:"day"`
}

type exploitedSnapshot struct {
	AdvisoryID string `json:"advisory_id"`
	Day        int    `json:"day"`
}

type planSnapshot struct {
	Day      int       `json:"day"`
	Slots    int       `json:"slots"`
	Upgrades []Upgrade `json:"upgrades"`
}

// snapshotContent is the complete service state, used for export/import and
// for the atomic "snapshot" log record written on reset and import.
type snapshotContent struct {
	Teams        []teamSnapshot       `json:"teams"`
	FeedToken    string               `json:"feed_token"`
	ScannerToken string               `json:"scanner_token"`
	OpsToken     string               `json:"ops_token"`
	TokensHeld   []string             `json:"tokens_held"`
	Deployments  []*Deployment        `json:"deployments"`
	Releases     []releaseSnapshot    `json:"releases"`
	Advisories   []*Advisory          `json:"advisories"`
	Exposures    []*Exposure          `json:"exposures"`
	Plans        []*Plan              `json:"plans"`
	Idempotency  []*idempotencyRecord `json:"idempotency"`
	HighestDay   int                  `json:"highest_day"`
}

// ---- response envelope types ----

type releaseResponse struct {
	Package string `json:"package"`
	Version string `json:"version"`
	Day     int    `json:"day"`
}

type releaseEnvelope struct {
	Release releaseResponse `json:"release"`
}

type advisoryEnvelope struct {
	Advisory *Advisory `json:"advisory"`
}

type deploymentEnvelope struct {
	Deployment *Deployment `json:"deployment"`
}

type exposureResponse struct {
	DeploymentID string `json:"deployment_id"`
	AdvisoryID   string `json:"advisory_id"`
	Package      string `json:"package"`
	Version      string `json:"version"`
	OpenedDay    int    `json:"opened_day"`
	FixBy        int    `json:"fix_by"`
	Exploited    bool   `json:"exploited"`
	Overdue      bool   `json:"overdue"`
}

type exposuresEnvelope struct {
	Exposures []exposureResponse `json:"exposures"`
	HasMore   bool               `json:"has_more"`
}

type summaryEnvelope struct {
	Day           int   `json:"day"`
	OpenExposures int   `json:"open_exposures"`
	Overdue       int   `json:"overdue"`
	ExploitedOpen int   `json:"exploited_open"`
	Risk          int64 `json:"risk"`
}

type tokenResponse struct {
	Role   string `json:"role,omitempty"`
	TeamID string `json:"team_id,omitempty"`
	Day    int    `json:"day"`
}

type tokenEnvelope struct {
	Token tokenResponse `json:"token"`
}

type planResponse struct {
	Day      int       `json:"day"`
	Slots    int       `json:"slots"`
	Upgrades []Upgrade `json:"upgrades"`
}

type planEnvelope struct {
	Plan planResponse `json:"plan"`
}

// logRecord is one append-only log line.
type logRecord struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

func mustJSON(v interface{}) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
