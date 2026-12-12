package scenarios

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/assertions"
	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	"github.com/zarya8096-max/nero-sandbox/internal/faults"
	"github.com/zarya8096-max/nero-sandbox/internal/payments"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"gopkg.in/yaml.v3"
)

// Scenario is the YAML/JSON schema for an automated bot test scenario.
type Scenario struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Seed        int64  `yaml:"seed,omitempty" json:"seed,omitempty"`
	ResetBefore bool   `yaml:"reset_before,omitempty" json:"reset_before,omitempty"`
	Steps       []Step `yaml:"steps" json:"steps"`
}

// Step represents either an Action step or an Assertion step.
type Step struct {
	Action       string           `yaml:"action,omitempty" json:"action,omitempty"`
	Assert       *assertions.Spec `yaml:"assert,omitempty" json:"assert,omitempty"`
	Alias        string           `yaml:"alias,omitempty" json:"alias,omitempty"`
	User         string           `yaml:"user,omitempty" json:"user,omitempty"`
	Bot          string           `yaml:"bot,omitempty" json:"bot,omitempty"`
	Chat         string           `yaml:"chat,omitempty" json:"chat,omitempty"`
	Username     string           `yaml:"username,omitempty" json:"username,omitempty"`
	FirstName    string           `yaml:"first_name,omitempty" json:"first_name,omitempty"`
	LastName     string           `yaml:"last_name,omitempty" json:"last_name,omitempty"`
	IsPremium    bool             `yaml:"is_premium,omitempty" json:"is_premium,omitempty"`
	StarBalance  int              `yaml:"star_balance,omitempty" json:"star_balance,omitempty"`
	ChatType     string           `yaml:"chat_type,omitempty" json:"chat_type,omitempty"`
	Title        string           `yaml:"title,omitempty" json:"title,omitempty"`
	Role         string           `yaml:"role,omitempty" json:"role,omitempty"`
	Text         string           `yaml:"text,omitempty" json:"text,omitempty"`
	CallbackData string           `yaml:"callback_data,omitempty" json:"callback_data,omitempty"`
	Status       string           `yaml:"status,omitempty" json:"status,omitempty"`
	FaultType    string           `yaml:"fault_type,omitempty" json:"fault_type,omitempty"`
	Method       string           `yaml:"method,omitempty" json:"method,omitempty"`
	MaxCount     int              `yaml:"max_count,omitempty" json:"max_count,omitempty"`
	DelayMs      int              `yaml:"delay_ms,omitempty" json:"delay_ms,omitempty"`
	SnapshotName string           `yaml:"snapshot_name,omitempty" json:"snapshot_name,omitempty"`
	SkipPreCheck bool             `yaml:"skip_pre_checkout,omitempty" json:"skip_pre_checkout,omitempty"`
}

// StepResult captures the execution outcome of one scenario step.
type StepResult struct {
	Index      int    `json:"index"`
	Kind       string `json:"kind"` // action or assert
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	Message    string `json:"message"`
	DurationMs int64  `json:"duration_ms"`
}

// RunReport captures the outcome of running one scenario.
type RunReport struct {
	ScenarioName string       `json:"scenario_name"`
	Passed       bool         `json:"passed"`
	DurationMs   int64        `json:"duration_ms"`
	Steps        []StepResult `json:"steps"`
	Error        string       `json:"error,omitempty"`
}

// SuiteReport aggregates multiple scenario reports.
type SuiteReport struct {
	Total      int         `json:"total"`
	Passed     int         `json:"passed"`
	Failed     int         `json:"failed"`
	DurationMs int64       `json:"duration_ms"`
	Scenarios  []RunReport `json:"scenarios"`
}

// Parse parses a YAML or JSON scenario document.
func Parse(raw string) (*Scenario, error) {
	var sc Scenario
	if err := yaml.Unmarshal([]byte(raw), &sc); err != nil {
		return nil, fmt.Errorf("parse scenario: %w", err)
	}
	if err := Validate(&sc); err != nil {
		return nil, err
	}
	return &sc, nil
}

// Validate checks scenario schema conformance before execution.
func Validate(sc *Scenario) error {
	if strings.TrimSpace(sc.Name) == "" {
		return errors.New("scenario 'name' is required")
	}
	if len(sc.Steps) == 0 {
		return errors.New("scenario must contain at least one step")
	}
	validActions := map[string]bool{
		"create_user": true, "create_bot": true, "create_chat": true,
		"add_member": true, "send_message": true, "click_button": true,
		"simulate_payment": true, "enable_fault": true, "clear_faults": true,
		"snapshot_create": true, "snapshot_restore": true, "reset_state": true,
		"sleep": true,
	}
	for i, st := range sc.Steps {
		if st.Action == "" && st.Assert == nil {
			return fmt.Errorf("step %d must define either 'action' or 'assert'", i+1)
		}
		if st.Action != "" && st.Assert != nil {
			return fmt.Errorf("step %d cannot define both 'action' and 'assert'", i+1)
		}
		if st.Action != "" && !validActions[st.Action] {
			return fmt.Errorf("step %d: unsupported action %q", i+1, st.Action)
		}
		if st.Assert != nil && !assertions.SupportedTypes[st.Assert.Type] {
			return fmt.Errorf("step %d: unsupported assertion type %q", i+1, st.Assert.Type)
		}
	}
	return nil
}

// Runner executes scenarios against an emulator.Service.
type Runner struct {
	svc     *emulator.Service
	asserts *assertions.Engine
}

// NewRunner creates a Scenario Runner.
func NewRunner(svc *emulator.Service) *Runner {
	return &Runner{
		svc:     svc,
		asserts: assertions.NewEngineWithBus(svc.Store, svc.Bus),
	}
}

// RunScenarioYAML satisfies emulator.ScenarioRunnerHook.
func (r *Runner) RunScenarioYAML(ctx context.Context, projectID, content string) (any, error) {
	sc, err := Parse(content)
	if err != nil {
		return nil, err
	}
	return r.Run(ctx, projectID, sc), nil
}

// Run executes a single Scenario and persists the TestRunRecord.
func (r *Runner) Run(ctx context.Context, projectID string, sc *Scenario) *RunReport {
	start := time.Now()
	if projectID == "" {
		projectID = "default"
	}
	report := &RunReport{
		ScenarioName: sc.Name,
		Passed:       true,
		Steps:        make([]StepResult, 0, len(sc.Steps)),
	}

	if sc.Seed != 0 {
		r.svc.Faults.SetSeed(sc.Seed)
	}
	if sc.ResetBefore {
		_ = r.svc.Store.ResetProject(ctx, projectID, true)
		r.svc.Faults.Clear()
	}

	userAliases := map[string]int64{}
	botAliases := map[string]int64{}
	chatAliases := map[string]int64{}
	snapAliases := map[string]string{}

	// Pre-populate default bot/user if present
	if bots, err := r.svc.Store.ListBots(ctx, projectID); err == nil && len(bots) > 0 {
		botAliases["default"] = bots[0].ID
		for _, b := range bots {
			botAliases[b.Username] = b.ID
		}
	}
	if users, err := r.svc.Store.ListUsers(ctx, projectID); err == nil && len(users) > 0 {
		userAliases["default"] = users[0].ID
		for _, u := range users {
			if u.Username != "" {
				userAliases[u.Username] = u.ID
			}
		}
	}

	resolveUser := func(alias string) int64 {
		if alias == "" {
			return userAliases["default"]
		}
		return userAliases[alias]
	}
	resolveBot := func(alias string) int64 {
		if alias == "" {
			return botAliases["default"]
		}
		return botAliases[alias]
	}
	resolveChat := func(chatAlias, userAlias string) int64 {
		if chatAlias != "" {
			if id, ok := chatAliases[chatAlias]; ok {
				return id
			}
		}
		return resolveUser(userAlias)
	}

	for idx, st := range sc.Steps {
		stepStart := time.Now()
		if st.Assert != nil {
			spec := *st.Assert
			if spec.ChatID == 0 && (st.Chat != "" || st.User != "") {
				spec.ChatID = resolveChat(st.Chat, st.User)
			}
			if spec.UserID == 0 && st.User != "" {
				spec.UserID = resolveUser(st.User)
			}
			if spec.BotID == 0 && st.Bot != "" {
				spec.BotID = resolveBot(st.Bot)
			}
			res := r.asserts.Evaluate(ctx, projectID, spec)
			sr := StepResult{
				Index:      idx + 1,
				Kind:       "assert",
				Name:       spec.Type,
				Passed:     res.Passed,
				Message:    res.Message,
				DurationMs: res.DurationMs,
			}
			report.Steps = append(report.Steps, sr)
			if !res.Passed {
				report.Passed = false
				report.Error = res.Message
				break
			}
			continue
		}

		// Execute action step
		msg, err := r.execAction(ctx, projectID, st, userAliases, botAliases, chatAliases, snapAliases, resolveUser, resolveBot, resolveChat)
		sr := StepResult{
			Index:      idx + 1,
			Kind:       "action",
			Name:       st.Action,
			Passed:     err == nil,
			Message:    msg,
			DurationMs: time.Since(stepStart).Milliseconds(),
		}
		if err != nil {
			sr.Message = err.Error()
			report.Steps = append(report.Steps, sr)
			report.Passed = false
			report.Error = fmt.Sprintf("step %d (%s): %v", idx+1, st.Action, err)
			break
		}
		report.Steps = append(report.Steps, sr)
	}

	report.DurationMs = time.Since(start).Milliseconds()

	status := "passed"
	if !report.Passed {
		status = "failed"
	}
	repJSON, _ := json.Marshal(report)
	_ = r.svc.Store.CreateTestRun(ctx, &storage.TestRunRecord{
		ProjectID:    projectID,
		ScenarioName: sc.Name,
		Status:       status,
		DurationMs:   report.DurationMs,
		ReportJSON:   string(repJSON),
	})
	return report
}

func (r *Runner) execAction(
	ctx context.Context,
	projectID string,
	st Step,
	userAliases, botAliases, chatAliases map[string]int64,
	snapAliases map[string]string,
	resolveUser, resolveBot func(string) int64,
	resolveChat func(string, string) int64,
) (string, error) {
	switch st.Action {
	case "create_user":
		first := st.FirstName
		if first == "" {
			first = st.Username
		}
		if first == "" {
			first = "TestUser"
		}
		u := &storage.UserRecord{
			ProjectID:   projectID,
			Username:    st.Username,
			FirstName:   first,
			LastName:    st.LastName,
			IsPremium:   st.IsPremium,
			StarBalance: st.StarBalance,
		}
		if err := r.svc.Store.CreateUser(ctx, u); err != nil {
			return "", err
		}
		_ = r.svc.EnsurePrivateChat(ctx, projectID, u)
		if st.Alias != "" {
			userAliases[st.Alias] = u.ID
		}
		if u.Username != "" {
			userAliases[u.Username] = u.ID
		}
		if userAliases["default"] == 0 {
			userAliases["default"] = u.ID
		}
		return fmt.Sprintf("created user %d (%s)", u.ID, u.FirstName), nil

	case "create_bot":
		uname := st.Username
		if uname == "" {
			uname = "scenario_bot"
		}
		b := &storage.BotRecord{
			ProjectID:     projectID,
			Username:      uname,
			FirstName:     st.FirstName,
			PrivacyMode:   true,
			CanJoinGroups: true,
		}
		if b.FirstName == "" {
			b.FirstName = uname
		}
		if err := r.svc.Store.CreateBot(ctx, b); err != nil {
			return "", err
		}
		if st.Alias != "" {
			botAliases[st.Alias] = b.ID
		}
		botAliases[b.Username] = b.ID
		if botAliases["default"] == 0 {
			botAliases["default"] = b.ID
		}
		return fmt.Sprintf("created bot %d (@%s)", b.ID, b.Username), nil

	case "create_chat":
		ct := st.ChatType
		if ct == "" {
			ct = "supergroup"
		}
		c := &storage.ChatRecord{
			ProjectID: projectID,
			Type:      ct,
			Title:     st.Title,
			Username:  st.Username,
		}
		if err := r.svc.Store.CreateChat(ctx, c); err != nil {
			return "", err
		}
		if st.Alias != "" {
			chatAliases[st.Alias] = c.ID
		}
		return fmt.Sprintf("created %s chat %d (%s)", ct, c.ID, c.Title), nil

	case "add_member":
		chatID := chatAliases[st.Chat]
		userID := resolveUser(st.User)
		if st.Bot != "" {
			userID = resolveBot(st.Bot)
		}
		if chatID == 0 || userID == 0 {
			return "", errors.New("add_member requires valid chat and user/bot alias")
		}
		role := st.Role
		if role == "" {
			role = "member"
		}
		m := &storage.ChatMemberRecord{
			ChatID:             chatID,
			UserID:             userID,
			Status:             role,
			CanSendMessages:    true,
			CanSendPolls:       true,
			CanSendOtherMsgs:   true,
			CanManageChat:      role == "administrator" || role == "creator",
			CanDeleteMessages:  role == "administrator" || role == "creator",
			CanRestrictMembers: role == "administrator" || role == "creator",
			CanPromoteMembers:  role == "administrator" || role == "creator",
			CanPinMessages:     role == "administrator" || role == "creator",
			CanPostMessages:    role == "administrator" || role == "creator",
		}
		if err := r.svc.Store.UpsertChatMember(ctx, m); err != nil {
			return "", err
		}
		return fmt.Sprintf("added %d as %s to chat %d", userID, role, chatID), nil

	case "send_message":
		uid := resolveUser(st.User)
		cid := resolveChat(st.Chat, st.User)
		bid := resolveBot(st.Bot)
		rec, err := r.svc.SendUserMessage(ctx, emulator.SendUserMessageInput{
			ProjectID: projectID,
			BotID:     bid,
			UserID:    uid,
			ChatID:    cid,
			Text:      st.Text,
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("sent message #%d: %q", rec.MessageID, st.Text), nil

	case "click_button":
		uid := resolveUser(st.User)
		cid := resolveChat(st.Chat, st.User)
		bid := resolveBot(st.Bot)
		msgs, _, err := r.svc.Store.ListMessages(ctx, projectID, cid, "", 200, 0)
		if err != nil {
			return "", err
		}
		// Find latest bot message containing the matching button
		var targetMsgID int64
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Deleted || msgs[i].ReplyMarkupJSON == "" {
				continue
			}
			if strings.Contains(strings.ToLower(msgs[i].ReplyMarkupJSON), strings.ToLower(st.Text)) ||
				(st.CallbackData != "" && strings.Contains(msgs[i].ReplyMarkupJSON, st.CallbackData)) {
				targetMsgID = msgs[i].MessageID
				break
			}
		}
		if targetMsgID == 0 {
			return "", fmt.Errorf("no message with button %q found in chat %d", st.Text, cid)
		}
		cb, err := r.svc.ClickInlineButton(ctx, emulator.ClickButtonInput{
			ProjectID:    projectID,
			BotID:        bid,
			UserID:       uid,
			ChatID:       cid,
			MessageID:    targetMsgID,
			ButtonText:   st.Text,
			CallbackData: st.CallbackData,
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("clicked button %q (callback_query=%s)", st.Text, cb.ID), nil

	case "simulate_payment":
		uid := resolveUser(st.User)
		bid := resolveBot(st.Bot)
		invs, err := r.svc.Store.ListInvoices(ctx, projectID, bid)
		if err != nil || len(invs) == 0 {
			return "", errors.New("no pending invoice found to simulate payment")
		}
		target := invs[0]
		inv, err := r.svc.Payments.SimulatePayment(ctx, payments.SimulatePaymentInput{
			InvoiceID:       target.ID,
			UserID:          uid,
			Status:          st.Status,
			DelayMs:         st.DelayMs,
			SkipPreCheckout: st.SkipPreCheck,
		}, r.svc)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("simulated payment on %s -> status=%s", inv.ID, inv.Status), nil

	case "enable_fault":
		rule, err := r.svc.Faults.AddRule(faults.Rule{
			Type:     faults.FaultType(st.FaultType),
			BotID:    resolveBot(st.Bot),
			Method:   st.Method,
			MaxCount: st.MaxCount,
			DelayMs:  st.DelayMs,
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("enabled fault %s (%s)", rule.ID, rule.Type), nil

	case "clear_faults":
		r.svc.Faults.Clear()
		return "cleared all faults", nil

	case "snapshot_create":
		snap, err := r.svc.Store.CreateSnapshot(ctx, projectID, st.SnapshotName)
		if err != nil {
			return "", err
		}
		if st.SnapshotName != "" {
			snapAliases[st.SnapshotName] = snap.ID
		}
		return fmt.Sprintf("created snapshot %s", snap.ID), nil

	case "snapshot_restore":
		id := st.SnapshotName
		if mapped, ok := snapAliases[id]; ok {
			id = mapped
		}
		snap, err := r.svc.Store.RestoreSnapshot(ctx, id)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("restored snapshot %s", snap.ID), nil

	case "reset_state":
		if err := r.svc.Store.ResetProject(ctx, projectID, true); err != nil {
			return "", err
		}
		return "reset project state", nil

	case "sleep":
		ms := st.DelayMs
		if ms <= 0 {
			ms = 100
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Duration(ms) * time.Millisecond):
		}
		return fmt.Sprintf("slept %dms", ms), nil
	}
	return "", fmt.Errorf("unknown action %q", st.Action)
}

// DiscoverFiles finds all .yaml, .yml, and .json scenario files under a file or directory path.
func DiscoverFiles(target string) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{target}, nil
	}
	var files []string
	err = filepath.WalkDir(target, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".yaml" || ext == ".yml" || ext == ".json" {
			files = append(files, p)
		}
		return nil
	})
	return files, err
}

// RunSuite executes multiple scenario files (optionally in parallel using isolated projects).
func RunSuite(ctx context.Context, svc *emulator.Service, files []string, parallel bool) (*SuiteReport, error) {
	start := time.Now()
	suite := &SuiteReport{
		Total:     len(files),
		Scenarios: make([]RunReport, len(files)),
	}
	runner := NewRunner(svc)

	runOne := func(i int, path string) {
		raw, err := os.ReadFile(path)
		if err != nil {
			suite.Scenarios[i] = RunReport{ScenarioName: filepath.Base(path), Passed: false, Error: err.Error()}
			return
		}
		sc, err := Parse(string(raw))
		if err != nil {
			suite.Scenarios[i] = RunReport{ScenarioName: filepath.Base(path), Passed: false, Error: err.Error()}
			return
		}
		projID := "default"
		if parallel {
			projID = fmt.Sprintf("suite_%d_%d", i, time.Now().UnixNano()%100000)
			_ = svc.Store.CreateProject(ctx, &storage.Project{ID: projID, Name: projID})
		}
		rep := runner.Run(ctx, projID, sc)
		suite.Scenarios[i] = *rep
	}

	if parallel {
		var wg sync.WaitGroup
		for i, f := range files {
			wg.Add(1)
			go func(idx int, fp string) {
				defer wg.Done()
				runOne(idx, fp)
			}(i, f)
		}
		wg.Wait()
	} else {
		for i, f := range files {
			runOne(i, f)
		}
	}

	for _, r := range suite.Scenarios {
		if r.Passed {
			suite.Passed++
		} else {
			suite.Failed++
		}
	}
	suite.DurationMs = time.Since(start).Milliseconds()
	return suite, nil
}

// FormatJSON renders a SuiteReport as pretty JSON.
func FormatJSON(s *SuiteReport) (string, error) {
	b, err := json.MarshalIndent(s, "", "  ")
	return string(b), err
}

// FormatJUnitXML renders a SuiteReport in standard JUnit XML for CI pipelines.
func FormatJUnitXML(s *SuiteReport) (string, error) {
	type junitFailure struct {
		Message string `xml:"message,attr"`
		Body    string `xml:",chardata"`
	}
	type junitTestCase struct {
		XMLName xml.Name      `xml:"testcase"`
		Name    string        `xml:"name,attr"`
		Time    string        `xml:"time,attr"`
		Failure *junitFailure `xml:"failure,omitempty"`
	}
	type junitTestSuite struct {
		XMLName  xml.Name        `xml:"testsuite"`
		Name     string          `xml:"name,attr"`
		Tests    int             `xml:"tests,attr"`
		Failures int             `xml:"failures,attr"`
		Time     string          `xml:"time,attr"`
		Cases    []junitTestCase `xml:"testcase"`
	}

	ts := junitTestSuite{
		Name:     "nero-sandbox",
		Tests:    s.Total,
		Failures: s.Failed,
		Time:     fmt.Sprintf("%.3f", float64(s.DurationMs)/1000.0),
	}
	for _, sc := range s.Scenarios {
		tc := junitTestCase{
			Name: sc.ScenarioName,
			Time: fmt.Sprintf("%.3f", float64(sc.DurationMs)/1000.0),
		}
		if !sc.Passed {
			tc.Failure = &junitFailure{Message: sc.Error, Body: sc.Error}
		}
		ts.Cases = append(ts.Cases, tc)
	}
	out, err := xml.MarshalIndent(ts, "", "  ")
	if err != nil {
		return "", err
	}
	return xml.Header + string(out) + "\n", nil
}
