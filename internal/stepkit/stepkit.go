// Package stepkit provides the shared step-rendering pipeline used by every
// workflow (spec, plan, implement). It owns mustache template lookup, standard
// template-variable assembly, and the Result serialization pattern. Each
// workflow injects its own path conventions via a PathStrategy and its own
// Result struct shape via a ResultBuilder closure.
package stepkit

import (
	"fmt"
	"io/fs"
	"maps"
	"strings"

	"github.com/cbroglie/mustache"
	"github.com/hivecommons/spektacular/internal/autocommit"
	"github.com/hivecommons/spektacular/internal/config"
	"github.com/hivecommons/spektacular/internal/store"
	"github.com/hivecommons/spektacular/internal/workflow"
	"github.com/hivecommons/spektacular/internal/workingcontext"
	"github.com/hivecommons/spektacular/templates"
)

// PathStrategy injects workflow-specific template variables and reports the
// location of the workflow's primary document for its Result struct.
//
// A document Spektacular owns may not be on disk at all, so the template
// variables a strategy provides name documents by address (a spec name, a
// plan name) and never by host path: an instruction points an agent at the
// CLI command that reads the document, not at a file to open.
type PathStrategy interface {
	// PathVars returns the workflow-specific template variables given the
	// workflow instance name (e.g. plan name, spec name) and the store root.
	PathVars(instanceName, storeRoot string) map[string]any
	// PrimaryLocation returns where the workflow's primary document is kept,
	// relative to the folder holding the config file that declares its store
	// (e.g. "plans/<name>/plan.md"). It populates the Result struct's primary
	// path field.
	PrimaryLocation(instanceName string) string
}

// StepRequest bundles the inputs to WriteStepResult.
type StepRequest struct {
	StepName     string
	NextStep     string
	TemplatePath string
	Strategy     PathStrategy
	// Extra holds per-callback template variables that take precedence over
	// both standard vars and Strategy vars.
	Extra map[string]any
}

// ResultBuilder constructs a workflow-specific result struct. It receives the
// step name, the workflow instance name (plan/spec name), the primary path,
// and the rendered instruction text.
type ResultBuilder func(stepName, instanceName, primaryPath, instruction string) any

// workingContextFooterPath is the shared fragment WriteStepResult appends to
// every step instruction that has a next step.
const workingContextFooterPath = "partials/working-context-footer.md"

// footerlessSteps are the continuing steps, per workflow kind, that get no
// working-context footer. Each does work the plan already describes, or
// commits documents already drafted, so it takes no decision worth carrying
// to a resumed session; refreshing the working context on every one of them
// cost a turn per step, most of all inside the implement task loop. The step
// that closes the loop (update_changelog, for a task) still carries the
// footer, and the CLI records a goal check's decisions itself.
var footerlessSteps = map[string]map[string]bool{
	"plan":      {"assemble": true, "write_plan": true, "write_context": true, "write_research": true},
	"implement": {"analyze": true, "implement": true, "test": true, "verify": true, "check_goal": true, "update_plan": true},
}

// carriesWorkingContextFooter reports whether a step of the given workflow
// kind ends with the working-context footer: every continuing step except the
// footerless ones.
func carriesWorkingContextFooter(kind, step, next string) bool {
	return next != "" && !footerlessSteps[kind][step]
}

// traceMarkingPartialPath is the shared fragment WriteStepResult appends to
// every step instruction, straight after the step's own text: it tells the
// agent to mark each helper-agent launch and each question to the user as a
// span, naming the step's own span as the parent.
const traceMarkingPartialPath = "partials/trace-marking.md"

// orchestratedPartialPath is the shared fragment WriteStepResult appends to
// every step of an orchestrated workflow, telling the agent to hand its
// stops back to the orchestrator that started it rather than ask the user.
const orchestratedPartialPath = "partials/orchestrated-stop.md"

// unattendedPartialPath is the shared fragment WriteStepResult appends to
// every step of an unattended spec workflow, telling the agent to draft each
// section without stopping and record what it assumed for the review.
const unattendedPartialPath = "partials/unattended.md"

// gitCommitPartialPath is the shared fragment WriteStepResult appends to the
// steps that lead into an automatic git commit.
const gitCommitPartialPath = "partials/git-commit-message.md"

// WriteStepResult renders the step's template, builds a workflow-specific
// result via the supplied builder, and writes it to the output writer.
//
// Every step instruction gets the trace block
// (templates/partials/trace-marking.md) appended straight after its own
// text, naming the step's span as the parent of the spans the agent starts.
//
// When the step has a next step, the rendered working-context footer
// (templates/partials/working-context-footer.md) is appended after a
// horizontal rule, so every continuing step ends with the identical
// keep-context-current paragraph and step templates never carry their own
// copy. Terminal steps (NextStep == "") and the footerless steps get no
// footer.
//
// The variable merge order is: standard vars → strategy path vars → extras.
// Later entries win, so Extra can override both standard vars and strategy
// vars. The "name" key is pulled from workflow data to resolve the instance
// name passed to the strategy and the result builder.
func WriteStepResult(
	req StepRequest,
	data workflow.Data,
	out workflow.ResultWriter,
	st store.Store,
	cfg workflow.Config,
	build ResultBuilder,
) error {
	if req.Strategy == nil {
		return fmt.Errorf("stepkit: StepRequest.Strategy is required")
	}
	if build == nil {
		return fmt.Errorf("stepkit: ResultBuilder is required")
	}

	instanceName := GetString(data, "name")

	var storeRoot string
	if st != nil {
		storeRoot = st.Root()
	}
	pathVars := req.Strategy.PathVars(instanceName, storeRoot)

	// An orchestrated workflow is a lane: its working notes are its own, and
	// its stops go back to the orchestrator that started it.
	orchestrated, _ := data.Get("orchestrated")
	isOrchestrated, _ := orchestrated.(bool)
	// A run the user started with worktrees on is a lane too, with notes of
	// its own, but it is not orchestrated: it never hands back.
	lane, _ := data.Get("lane")
	isLane, _ := lane.(bool)
	// An unattended run drafts every section without the user and leaves
	// the result for one review at the end.
	unattended, _ := data.Get("unattended")
	isUnattended, _ := unattended.(bool)
	workingContextPath := workingcontext.RelPath
	if isOrchestrated || isLane {
		workingContextPath = workflow.LaneNotesRel(cfg.Kind, instanceName)
	}

	vars := map[string]any{
		"orchestrated":         isOrchestrated,
		"unattended":           isUnattended,
		"working_context_path": workingContextPath,
		"step":                 req.StepName,
		"title":                StepTitle(req.StepName),
		"next_step":            req.NextStep,
		"config":               map[string]any{"command": cfg.Command},
		// command is the spelling shared fragments use, so one fragment
		// renders identically here and in install-time skills.
		"command": cfg.Command,
		// trace_parent is the composite id of this step's span, which the
		// trace block names as the parent of the spans the agent starts. It
		// is empty on the terminal step.
		"trace_parent": cfg.StepSpan,
	}
	maps.Copy(vars, pathVars)
	maps.Copy(vars, req.Extra)

	instruction, err := RenderTemplate(req.TemplatePath, vars)
	if err != nil {
		return err
	}
	// The trace block is part of what the step asks of the agent, so it
	// comes first, before the blocks about how the step ends.
	trace, err := RenderTemplate(traceMarkingPartialPath, vars)
	if err != nil {
		return err
	}
	instruction = strings.TrimRight(instruction, "\n") + "\n\n---\n\n" + strings.TrimRight(trace, "\n") + "\n"
	if isOrchestrated {
		partial, err := RenderTemplate(orchestratedPartialPath, vars)
		if err != nil {
			return err
		}
		instruction = strings.TrimRight(instruction, "\n") + "\n\n---\n\n" + partial
	}
	if isUnattended {
		partial, err := RenderTemplate(unattendedPartialPath, vars)
		if err != nil {
			return err
		}
		instruction = strings.TrimRight(instruction, "\n") + "\n\n---\n\n" + partial
	}
	// The git-commit instruction goes before the working-context footer, so
	// the footer stays last on every continuing step exactly as before.
	worktrees := len(cfg.CodeRoots) > 0
	if point := autocommit.LeadsToCommitForRun(cfg.AutoCommit, cfg.Kind, req.StepName, req.NextStep, worktrees); point != autocommit.PointNone {
		commitVars := maps.Clone(vars)
		commitVars["commit"] = map[string]any{
			"point":     string(point),
			"milestone": point == autocommit.PointMilestone,
			// A completion commit that ends a single-task run early can also
			// close a milestone in full mode, and must then name it.
			"may_close_milestone": point == autocommit.PointCompletion && cfg.AutoCommit == config.AutoCommitFull && req.StepName == "update_changelog",
			// An implement run in its own worktrees commits its code on the
			// spec's branch even with automatic commits off, and nothing else.
			"code_only": autocommit.CodeOnly(cfg.AutoCommit, cfg.Kind, worktrees),
			"kind":      cfg.Kind,
			"spec_name": instanceName,
			"tmp_path":  autocommit.MessageTmpPath(instanceName),
			// Plan and implement gotos carry the spec name, which routes them
			// to the right workflow; a spec goto takes none.
			"goto_name": gotoName(cfg.Kind, instanceName),
		}
		partial, err := RenderTemplate(gitCommitPartialPath, commitVars)
		if err != nil {
			return err
		}
		instruction = strings.TrimRight(instruction, "\n") + "\n\n---\n\n" + partial
	}
	if carriesWorkingContextFooter(cfg.Kind, req.StepName, req.NextStep) {
		footer, err := RenderTemplate(workingContextFooterPath, vars)
		if err != nil {
			return err
		}
		instruction = strings.TrimRight(instruction, "\n") + "\n\n---\n\n" + footer
	}

	return out.WriteResult(build(req.StepName, instanceName, req.Strategy.PrimaryLocation(instanceName), instruction))
}

// gotoName is the name a goto for this workflow kind carries: the spec name
// for plan and implement, which route by it, and nothing for any other kind.
func gotoName(kind, name string) string {
	if kind == "plan" || kind == "implement" {
		return name
	}
	return ""
}

// StepTitle converts a snake_case step name like "acceptance_criteria" into
// a Title Case string like "Acceptance Criteria".
func StepTitle(name string) string {
	words := strings.Split(name, "_")
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// GetString is a convenience helper that reads a string value from workflow
// data and returns "" when the key is missing or the value is not a string.
func GetString(data workflow.Data, key string) string {
	v, ok := data.Get(key)
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

// RenderTemplate loads a mustache template from the embedded templates FS and
// renders it against the supplied data. Partial includes such as
// {{> partials/implement-plan-documents}} resolve from the same FS.
func RenderTemplate(templatePath string, data map[string]any) (string, error) {
	tmplBytes, err := templates.FS.ReadFile(templatePath)
	if err != nil {
		return "", fmt.Errorf("loading template %s: %w", templatePath, err)
	}
	return mustache.RenderPartials(string(tmplBytes), FSPartials{FS: templates.FS}, data)
}

// FSPartials resolves mustache partial includes ({{> partials/<name>}}) from
// an fs.FS by reading "<name>.md". Unlike mustache's own providers, a missing
// partial is an error rather than a silent empty render, so a mistyped include
// can never quietly drop shared prose from an instruction.
type FSPartials struct{ FS fs.FS }

var _ mustache.PartialProvider = FSPartials{}

// Get returns the raw template text of the named partial.
func (p FSPartials) Get(name string) (string, error) {
	b, err := fs.ReadFile(p.FS, name+".md")
	if err != nil {
		return "", fmt.Errorf("loading partial %s: %w", name, err)
	}
	return string(b), nil
}
