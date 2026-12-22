package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
)

// BindAgent is the agent's BIND deployment surface (agentapi.Client).
type BindAgent interface {
	BindStage(ctx context.Context, req agentapi.BindStageRequest) (*agentapi.BindStage, error)
	BindValidate(ctx context.Context, id string) (*agentapi.BindValidation, error)
	BindApply(ctx context.Context, id string) (*agentapi.BindApplyResult, error)
	BindVerify(ctx context.Context, req agentapi.BindVerifyRequest) (*agentapi.BindVerification, error)
	BindRestore(ctx context.Context, id string) (*agentapi.BindRestoreResult, error)
	BindDiscard(ctx context.Context, id string) error
	BindZoneStatus(ctx context.Context, req agentapi.BindZoneStatusRequest) (*agentapi.BindZoneStatusResponse, error)
}

var errNoBind = errors.New("the agent client has no BIND deployment operations")

func (t *TracedAgent) bind() (BindAgent, error) {
	b, ok := t.AgentClient.(BindAgent)
	if !ok {
		return nil, errNoBind
	}
	return b, nil
}

// BindStage stages a rendered BIND set; jobs record the paths and which
// changed, never the content (the TSIG secrets are registered with the log
// first, so nothing recorded can hold them).
func (t *TracedAgent) BindStage(ctx context.Context, req agentapi.BindStageRequest) (*agentapi.BindStage, error) {
	b, err := t.bind()
	if err != nil {
		return nil, err
	}
	l := From(ctx)
	l.Secrets(req.Secrets)
	start := time.Now()
	st, err := b.BindStage(ctx, req)
	if l == nil {
		return st, err
	}
	dur := time.Since(start)
	if err != nil {
		l.Record(Event{Kind: KindFile, Level: failLevel(ctx), DurationMS: dur.Milliseconds(),
			Message: fmt.Sprintf("Staging %d BIND files failed: %s%s", len(req.Files), l.Scrub(err.Error()), failSuffix(ctx))})
		return st, err
	}
	paths := make([]string, len(req.Files))
	for i, f := range req.Files {
		paths[i] = f.Path
	}
	e := Event{Kind: KindInfo, Level: LevelInfo, DurationMS: dur.Milliseconds(),
		Message: fmt.Sprintf("Staged %d BIND files in /run/easydns/stage/dns-%s: %d differ from the live files, %d to remove",
			len(req.Files), st.ID, len(st.Changed), len(st.Removed)),
		Output: strings.Join(paths, "\n")}
	if len(st.Changed) > 0 {
		e.Fields = map[string]string{"changed": strings.Join(st.Changed, "\n")}
	}
	l.Record(e)
	return st, nil
}

// BindValidate runs BIND's checks on a stage; jobs record each tool run and
// the problems.
func (t *TracedAgent) BindValidate(ctx context.Context, id string) (*agentapi.BindValidation, error) {
	b, err := t.bind()
	if err != nil {
		return nil, err
	}
	l := From(ctx)
	v, err := b.BindValidate(ctx, id)
	if l == nil {
		return v, err
	}
	if err != nil {
		l.Record(Event{Kind: KindCommand, Level: failLevel(ctx), Message: "BIND's checks could not run: " + l.Scrub(err.Error()) + failSuffix(ctx)})
		return v, err
	}
	for _, c := range v.Checks {
		code := 0
		lvl, verdict := LevelInfo, "passed"
		if !c.OK {
			code, lvl, verdict = 1, failLevel(ctx), "failed"
		}
		l.Record(Event{Kind: KindCommand, Level: lvl, Command: c.Command, ExitCode: &code, DurationMS: c.DurationMS,
			Message: fmt.Sprintf("Check %s: %s", verdict, c.Command)})
	}
	if len(v.Problems) > 0 {
		var ps []string
		for _, p := range v.Problems {
			ps = append(ps, BindProblemText(p))
		}
		lvl := LevelWarn
		if !v.OK {
			lvl = failLevel(ctx)
		}
		l.Record(Event{Kind: KindCommand, Level: lvl, Message: fmt.Sprintf("BIND reported %d problems", len(ps)), Output: strings.Join(ps, "\n")})
	}
	return v, nil
}

// BindProblemText is a BIND problem on one line: "file:line zone: message".
func BindProblemText(p agentapi.BindProblem) string {
	loc := p.File
	if p.Line > 0 {
		loc += fmt.Sprintf(":%d", p.Line)
	}
	if p.Zone != "" {
		z := "zone " + p.Zone
		if p.View != "" {
			z += " (view " + p.View + ")"
		}
		loc = strings.TrimSpace(loc + " " + z)
	}
	if loc != "" {
		loc += ": "
	}
	return loc + p.Message
}

// BindApply installs a staged set; jobs record the files and what named
// was told.
func (t *TracedAgent) BindApply(ctx context.Context, id string) (*agentapi.BindApplyResult, error) {
	b, err := t.bind()
	if err != nil {
		return nil, err
	}
	l := From(ctx)
	start := time.Now()
	res, err := b.BindApply(ctx, id)
	if l == nil {
		return res, err
	}
	dur := time.Since(start)
	if res != nil {
		for _, p := range res.Written {
			l.Record(Event{Kind: KindFile, Level: LevelInfo, Path: p, Action: "modified", Message: "Wrote " + p + " (atomically; the previous file is kept)"})
		}
		for _, p := range res.Removed {
			l.Record(Event{Kind: KindFile, Level: LevelInfo, Path: p, Action: "removed", Message: "Removed " + p + " (kept with the previous set)"})
		}
		for _, a := range res.Actions {
			l.Record(Event{Kind: KindService, Level: LevelInfo, Unit: "named.service", Action: a, Message: a})
		}
	}
	if err != nil {
		l.Record(Event{Kind: KindError, Level: failLevel(ctx), DurationMS: dur.Milliseconds(), Message: "Installing the BIND files failed: " + l.Scrub(err.Error()) + failSuffix(ctx)})
		return res, err
	}
	l.Record(Event{Kind: KindInfo, Level: LevelInfo, DurationMS: dur.Milliseconds(),
		Message: fmt.Sprintf("Installed the BIND files: %d written, %d removed, %d unchanged; named: %s", len(res.Written), len(res.Removed), res.Unchanged, res.Reload)})
	return res, nil
}

// BindVerify checks named serves the zones; jobs record every check.
func (t *TracedAgent) BindVerify(ctx context.Context, req agentapi.BindVerifyRequest) (*agentapi.BindVerification, error) {
	b, err := t.bind()
	if err != nil {
		return nil, err
	}
	l := From(ctx)
	start := time.Now()
	v, err := b.BindVerify(ctx, req)
	if l == nil {
		return v, err
	}
	dur := time.Since(start)
	if err != nil {
		l.Record(Event{Kind: KindCommand, Level: failLevel(ctx), DurationMS: dur.Milliseconds(), Message: "Verification could not run: " + err.Error() + failSuffix(ctx)})
		return v, err
	}
	var lines []string
	for _, c := range v.Checks {
		s := fmt.Sprintf("%s via %s: serial %d", c.Zone, c.Via, c.Serial)
		if c.View != "" {
			s = fmt.Sprintf("%s (view %s) via %s: serial %d", c.Zone, c.View, c.Via, c.Serial)
		}
		if c.Rcode != "" {
			s += fmt.Sprintf(", %s, aa=%v", c.Rcode, c.AA)
		}
		if c.OK {
			s += ": ok"
		} else {
			s += ": " + c.Message
		}
		lines = append(lines, s)
	}
	e := Event{Kind: KindCommand, Level: LevelInfo, DurationMS: dur.Milliseconds(), Output: strings.Join(lines, "\n"), State: v.NamedState,
		Message: fmt.Sprintf("Verified %d zones on %d listeners: named %s, %d checks passed", len(req.Zones), len(req.Listeners), v.NamedState, len(v.Checks))}
	if !v.OK {
		e.Level = failLevel(ctx)
		e.Message = "Verification failed: " + strings.Join(v.Problems, "; ") + failSuffix(ctx)
	}
	l.Record(e)
	return v, nil
}

// BindRestore puts the previous set back; jobs record what it did.
func (t *TracedAgent) BindRestore(ctx context.Context, id string) (*agentapi.BindRestoreResult, error) {
	b, err := t.bind()
	if err != nil {
		return nil, err
	}
	l := From(ctx)
	res, err := b.BindRestore(ctx, id)
	if l == nil {
		return res, err
	}
	if res != nil {
		for _, p := range res.Restored {
			l.Record(Event{Kind: KindFile, Level: LevelInfo, Path: p, Action: "modified", Message: "Restored " + p})
		}
		for _, p := range res.Removed {
			l.Record(Event{Kind: KindFile, Level: LevelInfo, Path: p, Action: "removed", Message: "Removed " + p + " (the deployment created it)"})
		}
		for _, a := range res.Actions {
			l.Record(Event{Kind: KindService, Level: LevelInfo, Unit: "named.service", Action: a, Message: a})
		}
	}
	if err != nil {
		l.Record(Event{Kind: KindError, Level: failLevel(ctx), Message: "Putting the previous BIND files back failed: " + l.Scrub(err.Error()) + failSuffix(ctx)})
	}
	return res, err
}

// BindDiscard removes a stage.
func (t *TracedAgent) BindDiscard(ctx context.Context, id string) error {
	b, err := t.bind()
	if err != nil {
		return err
	}
	return b.BindDiscard(ctx, id)
}

// BindZoneStatus reports zones' state in named.
func (t *TracedAgent) BindZoneStatus(ctx context.Context, req agentapi.BindZoneStatusRequest) (*agentapi.BindZoneStatusResponse, error) {
	b, err := t.bind()
	if err != nil {
		return nil, err
	}
	return b.BindZoneStatus(ctx, req)
}

// BindPairAgent is the agent's BIND surface for an HA pair's node
// renders (agentapi.Client).
type BindPairAgent interface {
	BindZoneCopy(ctx context.Context, ref agentapi.BindZoneRef) (*agentapi.BindZoneCopy, error)
	BindRetransfer(ctx context.Context, req agentapi.BindRetransferRequest) (*agentapi.BindRetransferResponse, error)
}

// BindZoneCopy reads a standby copy of a zone; jobs record the zone and
// the serial, never the zone's text.
func (t *TracedAgent) BindZoneCopy(ctx context.Context, ref agentapi.BindZoneRef) (*agentapi.BindZoneCopy, error) {
	b, ok := t.AgentClient.(BindPairAgent)
	if !ok {
		return nil, errNoBind
	}
	start := time.Now()
	c, err := b.BindZoneCopy(ctx, ref)
	l := From(ctx)
	if l == nil {
		return c, err
	}
	name := ref.Zone
	if ref.View != "" {
		name += " (view " + ref.View + ")"
	}
	e := Event{Kind: KindInfo, Level: LevelInfo, DurationMS: time.Since(start).Milliseconds()}
	switch {
	case err != nil:
		e.Kind, e.Level, e.Message = KindFile, failLevel(ctx), fmt.Sprintf("Reading this node's standby copy of %s failed: %s%s", name, l.Scrub(err.Error()), failSuffix(ctx))
	case !c.Exists:
		e.Message = fmt.Sprintf("This node has no standby copy of %s", name)
	default:
		e.Message = fmt.Sprintf("Read this node's standby copy of %s: serial %d", name, c.Serial)
		if c.Note != "" {
			e.Message += " (" + l.Scrub(c.Note) + ")"
		}
	}
	l.Record(e)
	return c, err
}

// BindRetransfer has named transfer secondaries again.
func (t *TracedAgent) BindRetransfer(ctx context.Context, req agentapi.BindRetransferRequest) (*agentapi.BindRetransferResponse, error) {
	b, ok := t.AgentClient.(BindPairAgent)
	if !ok {
		return nil, errNoBind
	}
	return b.BindRetransfer(ctx, req)
}
