package templates_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/cbroglie/mustache"
	"github.com/hivecommons/spektacular/internal/stepkit"
	"github.com/hivecommons/spektacular/templates"
	"github.com/stretchr/testify/require"
)

// The spek-plan-epic skill drives the plan workflow for every outstanding spec
// of an epic through child agents. These tests pin its contract on the
// template itself, rendered exactly as the installer renders a workflow skill
// (mustache, partials from templates.FS, only {{command}} as data), so they
// hold before and after the skill is registered for installation.

const (
	planEpicSkill   = "skills/workflows/spek-plan-epic/SKILL.md"
	versionCheckRaw = "partials/version-check.md"
	traceMarkingRaw = "partials/trace-marking.md"
	traceHelpersRaw = "partials/trace-helpers.md"
)

// renderPlanEpicSkill renders the skill with the given command name and
// requires every partial and tag to resolve.
func renderPlanEpicSkill(t *testing.T, command string) string {
	t.Helper()
	out, err := mustache.RenderPartials(readTemplate(t, planEpicSkill), stepkit.FSPartials{FS: templates.FS},
		map[string]string{"command": command})
	require.NoError(t, err, "the skill must render with every partial resolved")
	require.NotContains(t, out, "{{", "no mustache tag may survive installation")
	return out
}

func installedPlanEpicSkill(t *testing.T) string {
	t.Helper()
	return renderPlanEpicSkill(t, installedCommand)
}

// planEpicBody is the rendered skill after its frontmatter.
func planEpicBody(t *testing.T, skill string) string {
	t.Helper()
	require.True(t, strings.HasPrefix(skill, "---\n"), "the skill must open with frontmatter")
	end := strings.Index(skill[4:], "\n---\n")
	require.GreaterOrEqual(t, end, 0, "the frontmatter must be closed")
	return skill[4+end+len("\n---\n"):]
}

// Criterion 1: the skill is triggered by plain wording.
func TestPlanEpicSkillIsTriggeredByPlainWording(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	require.Regexp(t, `(?m)^name: spek-plan-epic$`, skill)
	desc := regexp.MustCompile(`(?m)^description: (.*)$`).FindStringSubmatch(skill)
	require.Len(t, desc, 2, "the skill must carry a description line")
	requirePhrases(t, "the skill's trigger description", desc[1],
		`"plan this epic"`, `"plan the epic"`, `"plan <epic name>"`, `"plan all the specs in this epic"`,
	)
}

// The installed skill opens on the version check, renders {{command}}
// everywhere, and leaves no tag behind.
func TestPlanEpicSkillRendersLikeAnInstalledSkill(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	partial, err := mustache.Render(readTemplate(t, versionCheckRaw), map[string]string{"command": installedCommand})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(strings.TrimLeft(planEpicBody(t, skill), "\n"), strings.TrimRight(partial, "\n")),
		"the skill body must open with the version-check partial")

	// Every {{command}} in the skill and the partial renders to the command
	// passed, and no CLI mention is left hard-coded to "spektacular".
	raw := readTemplate(t, planEpicSkill)
	want := strings.Count(raw, "{{command}}") + strings.Count(readTemplate(t, versionCheckRaw), "{{command}}") +
		strings.Count(readTemplate(t, traceMarkingRaw), "{{command}}") + strings.Count(readTemplate(t, traceHelpersRaw), "{{command}}")
	custom := renderPlanEpicSkill(t, "spekx")
	require.Equal(t, want, strings.Count(custom, "spekx"), "every {{command}} must render to the installed command")
	require.NotRegexp(t, "`spektacular |\\bspektacular (status|plan|spec|epic|repo|version|migrate)\\b", custom,
		"no CLI mention may bypass {{command}}")
	requirePhrases(t, "the skill rendered with a custom command", flat(custom),
		"`spekx status <epic> --format json`",
		"`spekx plan new --data '{\"name\":\"<spec>\",\"orchestrated\":true}'`",
		"`spekx plan goto --data '{\"step\":\"<current_step>\",\"name\":\"<spec>\"}'`",
		"`spekx plan file read <spec> <doc>`",
		"`spekx plan file write <spec> <doc> --from <path>`",
		"`spekx epic list`",
		"`spekx repo list`",
		"`spekx epic summary read <epic>`",
		"`spekx epic summary write <epic> --data '{\"section\":\"<spec>\"}' --from <path>`",
		"`spekx epic summary write <epic> --data '{\"section\":\"decisions\"}' --from <path>`",
		"`spekx epic order <epic>`",
		"`spekx epic order <epic> --data '{\"unorder\":{\"spec\":\"<later>\",\"depends_on\":\"<earlier>\"}}'`",
	)
}

// Criterion 2: only specs without a plan are planned, in dependency order,
// with independent specs started together.
func TestPlanEpicSkillPlansOutstandingSpecsInDependencyOrder(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	loop := flat(section(t, skill, "# Step 2: The loop"))
	requirePhrases(t, "the loop", loop,
		"A child that handed back a `QUESTION:` and is waiting for its answer still counts as running.",
		"Never start a second child for a spec that already has one, waiting or not.")
	requirePhrases(t, "The loop", loop,
		"Repeat until nothing is left to start and no child is running",
		"Run `"+installedCommand+" status <epic> --format json`. Read `epic.run` and, for each spec, `run.plan`.",
		"`run.plan.state` is `in_progress` and has no child running, start a child to **resume** it, at the `current_step` reported.",
		"`run.plan.state` is `ready`, start a child to **start** it.",
		"Specs that are `done` are skipped; specs that are `blocked` wait for the specs in their `waiting_on`.",
		"independent specs are planned in overlapping time",
		"Start every ready spec; there is no limit on how many run at once.",
		"**In a headless session, keep every child inside your turn.**",
		"start the ready specs as foreground sub-agents in a single message, so they still run in overlapping time, and handle every hand-back (Step 4) before you end the turn.",
		"Problems never block planning",
	)

	child := flat(section(t, skill, "# Step 3: The child prompt"))
	requirePhrases(t, "The child prompt", child,
		"to **start**: run `"+installedCommand+` plan new --data '{"name":"<spec>","orchestrated":true}'`+"`",
		"to **resume**: run the same `plan new` command. It returns a resume report for the spec's lane instead of starting over",
		"then run the `goto` it gives, `"+installedCommand+` plan goto --data '{"step":"<current_step>","name":"<spec>"}'`+"`",
		"Follow the `spek-plan` skill.",
	)

	what := flat(section(t, skill, "# What this skill does"))
	requirePhrases(t, "What this skill does", what,
		"Specs that do not depend on each other are planned side by side",
		"a spec whose dependencies are not yet planned waits for them",
		"an epic is never planned or implemented",
	)
}

// askMention finds every instruction to ask, or not to ask, something.
var askMention = regexp.MustCompile(`(?i)\bask\w*`)

// Criterion 3: the only user stops are genuine open questions relayed from a
// child and the end-of-planning review; the only other question is which
// epic is meant, when that is ambiguous.
func TestPlanEpicSkillStopsOnlyForQuestionsAndTheReview(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	relay := flat(section(t, skill, "# Step 4: Handling a hand-back"))
	requirePhrases(t, "Handling a hand-back", relay,
		"**`QUESTION:`** — put the question to the user.",
		"Present it as ordinary text first, naming the spec, the options and the recommended default, then ask.",
		"the other children keep going",
		"Send the user's answer back to the same child",
		"Do one or the other, never both",
		"only one child may work on a spec at a time",
		"In a headless session, always start the fresh child, in the foreground",
	)

	review := flat(section(t, skill, "# Step 7: The end-of-planning review"))
	requirePhrases(t, "The end-of-planning review", review,
		"one summary entry for **every plan produced in this run**",
		"before anything is implemented",
		"Invite changes.",
		"Close the review on a direct confirmation question.",
		"Skip the review if no plan was produced in this run.",
	)

	questions := flat(section(t, skill, "## What counts as a genuine open question"))
	requirePhrases(t, "What counts as a genuine open question", questions,
		"A child never asks for approval of a section",
		"never asks the user to sign off its plan",
	)

	// Every mention of asking, outside the version-check partial, is one of
	// the sanctioned ones.
	partial, err := mustache.Render(readTemplate(t, versionCheckRaw), map[string]string{"command": installedCommand})
	require.NoError(t, err)
	body := flat(strings.Replace(planEpicBody(t, skill), partial, "", 1))
	allowed := []string{
		"ask the user which epic they mean, but only when it is still ambiguous",
		"you never ask the user anything yourself",
		// The shared trace block marks each question to the user as a wait.
		"Before you ask the user a question, run",
		"A child never asks for approval of a section, and never asks the user to sign off its plan.",
		"naming the spec, the options and the recommended default, then ask.",
		"so a question the user already answered is not asked again",
		"the walkthrough prepares a summary instead of asking for sign-off",
	}
	for _, loc := range askMention.FindAllStringIndex(body, -1) {
		lo, hi := max(0, loc[0]-80), min(len(body), loc[1]+80)
		window := body[lo:hi]
		ok := false
		for _, a := range allowed {
			if i := strings.Index(body, a); i >= 0 && i <= loc[0] && loc[1] <= i+len(a) {
				ok = true
				break
			}
		}
		require.Truef(t, ok, "unsanctioned stop for the user: %q", window)
	}
	require.NotContains(t, strings.ToLower(body), "approve each", "no per-section approval")
}

// Criterion 4: a genuine open question, the hand-back contract and stopping
// on failure are all defined.
func TestPlanEpicSkillDefinesHandBackAndStopping(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	contract := flat(section(t, skill, "## The hand-back contract"))
	requirePhrases(t, "The hand-back contract", contract,
		"final message whose **first line** is exactly one of",
		"`DONE: <spec>`", "`QUESTION: <spec>`", "`FAILED: <spec>`",
		"followed by the step it reached and the reason it cannot go on",
		"the question, the options, and the default it recommends",
	)

	questions := flat(section(t, skill, "## What counts as a genuine open question"))
	requirePhrases(t, "What counts as a genuine open question", questions,
		"Only a stop the plan workflow itself defines earns a question",
		"a design reference that does not resolve",
		"a disagreement with a referenced design",
		"a drafting decision with no reasonable default that only the user can settle",
		"Everything else the child decides itself, records as a drafting assumption",
	)

	child := flat(section(t, skill, "# Step 3: The child prompt"))
	requirePhrases(t, "The child prompt", child,
		"the hand-back contract and the definition of a genuine open question, below.",
	)

	handling := flat(section(t, skill, "# Step 4: Handling a hand-back"))
	requirePhrases(t, "Handling a hand-back", handling,
		"**`FAILED:`** — enter stopping mode.",
		"**The user declines to answer now**",
		"**Stopping mode:** start no new child, let the children already running finish, then go to the final report.",
		"Name the spec that stopped the run and why.",
	)
}

// Criterion 5: repeating the request resumes interrupted plans and skips
// finished ones.
func TestPlanEpicSkillResumesOnARepeatedRequest(t *testing.T) {
	what := flat(section(t, installedPlanEpicSkill(t), "# What this skill does"))
	requirePhrases(t, "What this skill does", what,
		"repeating the request after an interruption picks up exactly where the epic stands",
		"finished plans are skipped, and an interrupted plan resumes at the step it reached",
	)
}

// The orchestrator keeps its notes in working-context.md, restates the
// store-access rule to itself and to every child, reports progress and ends
// on a completed/skipped/outstanding report.
func TestPlanEpicSkillCarriesNotesStoreAccessProgressAndReport(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	require.Contains(t, flat(section(t, skill, "# What this skill does")), "`.spektacular/working-context.md`")

	store := flat(section(t, skill, "# Spektacular's files are reached through Spektacular"))
	requirePhrases(t, "the store-access rule", store,
		"Never use your own file tools on a store directory, and never build a store path by hand.",
		"`"+installedCommand+" plan file read`",
		"`"+installedCommand+" plan file write --from <path>`",
		"Every child prompt must restate this rule",
	)

	child := flat(section(t, skill, "# Step 3: The child prompt"))
	requirePhrases(t, "The child prompt", child,
		"the spec name, and the project root to work in;",
		"the store-access rule above, word for word;",
	)
	require.Contains(t, flat(section(t, skill, "# Step 1: Find the epic")),
		"Run `"+installedCommand+" repo list` and note the `root` of the project's own repo. Every child runs there.")

	progress := flat(section(t, skill, "# Step 5: Progress"))
	requirePhrases(t, "Progress", progress,
		"After every child you start and every hand-back, tell the user in one line which specs are being planned",
		"how many remain",
	)

	report := flat(section(t, skill, "# Step 8: The final report"))
	requirePhrases(t, "The final report", report,
		"End every run, finished or stopped",
		"**Completed in this run:**", "**Skipped:**", "**Still outstanding:**",
	)
}

// The tests below pin the epic's planning summary and automatic ordering.
// Their criteria describe what a live orchestrator does with the summary, so
// they can only be held to the instruction text the skill gives it.

// Summary criterion 1: each spec planned in a run gets its own section in the
// epic's summary, written by the orchestrator alone once the decisions are
// settled, with its manual checks, and sections for specs planned before are
// kept.
func TestPlanEpicSkillWritesOneSummarySectionPerPlannedSpec(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	store := flat(section(t, skill, "# Spektacular's files are reached through Spektacular"))
	requirePhrases(t, "the store-access rule", store,
		"The epic's planning summary is read with `"+installedCommand+" epic summary read <epic>`",
		"written one section at a time with `"+installedCommand+` epic summary write <epic> --data '{"section":"<section>"}' --from <path>`+"`",
		"only the orchestrator writes it, never a child.",
	)

	child := flat(section(t, skill, "# Step 3: The child prompt"))
	requirePhrases(t, "The child prompt", child,
		"that only you write the epic's planning summary, so the child never runs `"+installedCommand+" epic summary write`;",
	)

	contract := flat(section(t, skill, "## The hand-back contract"))
	requirePhrases(t, "The hand-back contract", contract,
		"the project-wide rules it relies on or decides, one per line,",
		"and the manual checks its Testing Approach sends to the test plan (success metrics and reviews a person must make), one per line.",
	)

	handling := flat(section(t, skill, "# Step 4: Handling a hand-back"))
	requirePhrases(t, "Handling a hand-back", handling,
		"**`DONE:`** — keep its summary for Step 6; nothing is written to the epic's planning summary yet, because the summary is produced only once every decision between the plans is settled.",
	)

	settle := flat(section(t, skill, "# Step 6: Settle decisions, then write the summary"))
	requirePhrases(t, "Settle decisions, then write the summary", settle,
		"**Write the summary.** For each spec planned in this run, and each one rebuilt above, stage its section and run `"+installedCommand+` epic summary write <epic> --data '{"section":"<spec>"}' --from <path>`+"`, then remove the scratch file.",
		"the project-wide rules, and a `### Manual checks` list of what a person will verify through the test plan (or says there are none), under `###` sub-headings only",
		"Sections for specs planned in earlier runs stay as they are.",
	)
}

// Summary criterion 2: when planning ends, overlapping specs are ordered and
// every dependency added is visible in the summary before the review.
func TestPlanEpicSkillOrdersOverlappingSpecsBeforeTheReview(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	settle := flat(section(t, skill, "# Step 6: Settle decisions, then write the summary"))
	requirePhrases(t, "Settle decisions, then write the summary", settle,
		"Once the loop ends, finished or stopped, run this step when a plan was produced in this run, or when a spec of the epic has a plan but no section in the epic's summary yet",
		"**Order overlapping specs.** Run `"+installedCommand+" epic order <epic>`.",
		"when their plans change the same files and nothing orders them yet",
		"logs each addition in the summary's \"Order added for shared files\" section",
		"These dependencies are written without putting them to the user first",
	)

	handling := flat(section(t, skill, "# Step 4: Handling a hand-back"))
	requirePhrases(t, "Stopping mode", handling,
		"Before the final report, still run Step 6 when its conditions hold.",
	)

	report := flat(section(t, skill, "# Step 8: The final report"))
	requirePhrases(t, "The final report", report,
		"**Dependencies added for shared files:** how many `epic order` added, each named in the summary.",
	)

	// Settling and ordering run after the loop and hand-backs, and before the
	// review; within Step 6, decisions are settled before the summary is
	// written, and the summary before ordering logs into it.
	headings := []string{
		"# Step 2: The loop\n", "# Step 4: Handling a hand-back\n", "# Step 5: Progress\n",
		"# Step 6: Settle decisions, then write the summary\n", "# Step 7: The end-of-planning review\n",
		"# Step 8: The final report\n",
	}
	prev := -1
	for _, h := range headings {
		i := strings.Index(skill, h)
		require.Greaterf(t, i, prev, "%q must follow the step before it", strings.TrimSpace(h))
		prev = i
	}
	gather := strings.Index(settle, "**Gather cross-plan disagreements.**")
	settleIdx := strings.Index(settle, "**Settle each one with the user, before any plan is final.**")
	write := strings.Index(settle, "**Write the summary.**")
	order := strings.Index(settle, "**Order overlapping specs.**")
	require.GreaterOrEqual(t, gather, 0)
	require.Less(t, gather, settleIdx)
	require.Less(t, settleIdx, write, "decisions are settled before the summary is written")
	require.Less(t, write, order, "the summary exists before epic order logs into it")
}

// Summary criterion 3: each disagreement between plans on a project-wide rule
// is put to the user with the plans involved and one proposed answer while
// planning, and the summary records it only once settled.
func TestPlanEpicSkillSettlesCrossPlanDisagreementsBeforeTheSummary(t *testing.T) {
	settle := flat(section(t, installedPlanEpicSkill(t), "# Step 6: Settle decisions, then write the summary"))
	requirePhrases(t, "Settle decisions, then write the summary", settle,
		"The planning summary is written only after this step's decisions are settled, so it never carries an open question.",
		"**Gather cross-plan disagreements.** Compare the project-wide rules in this run's `DONE:` summaries with each other and with the sections of any summary the epic already has",
		"Put each disagreement to the user as ordinary text first: the rule, every plan involved and what each does, and one proposed answer with a one-line reason.",
		"The user accepts the proposal or gives another answer.",
		"If the user declines to settle one now, enter stopping mode and write no summary: repeating the request comes back to this step.",
		"Then record the settled decisions with `"+installedCommand+` epic summary write <epic> --data '{"section":"decisions"}' --from <path>`+"`: one entry per decision naming the rule, the plans involved and the outcome",
	)
	require.NotContains(t, settle, "\"Open\"", "the summary never records an open decision")
}

// Summary criterion 4: the review presents the summary, decisions first, and
// a change the user asks for is made to the plan and to its section in the
// summary.
func TestPlanEpicSkillReviewPresentsDecisionsFirstAndKeepsPlanAndSummaryInStep(t *testing.T) {
	review := flat(section(t, installedPlanEpicSkill(t), "# Step 7: The end-of-planning review"))
	requirePhrases(t, "The end-of-planning review", review,
		"read the summary with `"+installedCommand+" epic summary read <epic>` and walk the user through it before anything is implemented",
		"Present it as plain text, section by section, decisions first: the decisions settled while planning, then the order added for shared files, then each plan with its manual checks.",
		"Apply each one both to the plan document it belongs to and to that spec's section of the summary, so the two never disagree.",
		"`"+installedCommand+" plan file write <spec> <doc> --from <path>`",
		"A change to the summary goes through `"+installedCommand+" epic summary write` the same way.",
		"run `"+installedCommand+` epic order <epic> --data '{"unorder":{"spec":"<later>","depends_on":"<earlier>"}}'`+"`",
		"planning never adds that dependency again",
	)
	require.NotContains(t, review, "open decision", "every decision is settled before the review")

	// Within the presentation order, decisions come before the plans.
	decisions := strings.Index(review, "the decisions settled while planning, then")
	order := strings.Index(review, "then the order added for shared files")
	plans := strings.Index(review, "then each plan with its manual checks.")
	require.GreaterOrEqual(t, decisions, 0)
	require.Less(t, decisions, order, "decisions are presented before the added order")
	require.Less(t, order, plans, "the added order is presented before the plans")
}

// Summary criterion 5: settling a disagreement, by accepting the proposal or
// choosing another answer, updates every plan involved before the summary
// records it.
func TestPlanEpicSkillSettlingADecisionUpdatesEveryPlanInvolved(t *testing.T) {
	settle := flat(section(t, installedPlanEpicSkill(t), "# Step 6: Settle decisions, then write the summary"))
	requirePhrases(t, "Settle decisions, then write the summary", settle,
		"Apply the outcome to every plan involved: read each document with `"+installedCommand+" plan file read <spec> <doc>`",
		"write it back with `"+installedCommand+" plan file write <spec> <doc> --from <path>`",
		"Update the kept `DONE:` summaries to match.",
	)
}

// Summary criterion 6: contradicting a recorded decision or a knowledge entry
// is a genuine question, never parked, and every other spec keeps planning
// while it waits.
func TestPlanEpicSkillCountsContradictionsAsGenuineQuestions(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	questions := flat(section(t, skill, "## What counts as a genuine open question"))
	requirePhrases(t, "What counts as a genuine open question", questions,
		"a plan choice that would contradict a decision the user recorded for that spec (in the spec, a design it references, or its interview notes where they still exist) or a knowledge entry",
		"A contradiction of a recorded decision or a knowledge entry is never parked as a drafting assumption, a task for a person or a note for the review.",
		"While one child waits on its question, every other child keeps planning.",
	)

	handling := flat(section(t, skill, "# Step 4: Handling a hand-back"))
	requirePhrases(t, "Handling a hand-back", handling,
		"While the user considers it, the other children keep going.",
	)
}

// A child that ends without a hand-back was cut off by its agent's limit on
// how long one sub-agent may run, not stopped by the workflow. The skill
// resumes it straight away, gives up after two cut-offs at the same step, and
// reports every resume with the remedy.
func TestPlanEpicSkillResumesAChildCutOffWithoutAHandBack(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	handling := flat(section(t, skill, "# Step 4: Handling a hand-back"))
	requirePhrases(t, "Handling a hand-back", handling,
		"**No hand-back at all**",
		"does not open with `DONE:`, `QUESTION:` or `FAILED:`",
		"cut off by the agent's own limit on how long one sub-agent may run",
		"Start a fresh child on the same spec straight away, on your own and without waiting for the user, with the **resume** prompt",
		"If a spec is cut off twice in a row at the same step in `status`, treat it as `FAILED:`.",
	)

	loop := flat(section(t, skill, "# Step 2: The loop"))
	requirePhrases(t, "The loop", loop,
		"A child that ended without a hand-back is no longer running (Step 4).",
	)

	report := flat(section(t, skill, "# Step 8: The final report"))
	requirePhrases(t, "The final report", report,
		"**Resumed after being cut off:**",
		"`session.maxTurns` in `~/.bob/settings/settings.json`",
	)
}

// The orchestrator never schedules its own wake-up while children run: a
// pending timer or recurring job keeps the session alive after the work is
// done. The rule sits in the loop, after the headless paragraph, which is
// pinned word for word.
func TestPlanEpicSkillNeverSetsATimedWakeUpWhileChildrenRun(t *testing.T) {
	loop := flat(section(t, installedPlanEpicSkill(t), "# Step 2: The loop"))

	rule := "**Never set a timed wake-up while children run.**"
	requirePhrases(t, "The loop", loop,
		rule,
		"Do not use a scheduled wake-up, a timer, a recurring job or a command that sleeps to check on your children",
		"each child's hand-back, or its completion notice, is what wakes you.",
		"A wake-up still pending once the work is done keeps the session running with nothing left to do.",
	)

	headless := "**In a headless session, keep every child inside your turn.** A session is headless when no one replies between your turns: you were started non-interactively, or your prompt says so. Being told that no one will answer is not on its own a reason to hold children in your turn; the reason is what a headless session does to a background child once your turn ends. Headless Claude Code stopped one about ten minutes after the main agent ended its turn, and its completion notice never woke the session (recorded on 2026-10-24 with Claude Code 2.1.310 by the background-child harbor probe). So instead of starting children in the background, start the ready specs as foreground sub-agents in a single message, so they still run in overlapping time, and handle every hand-back (Step 4) before you end the turn."
	require.Contains(t, loop, headless, "the headless paragraph must read as recorded from the probe")

	running := "A child that handed back a `QUESTION:` and is waiting for its answer still counts as running."
	require.Less(t, strings.Index(loop, headless), strings.Index(loop, rule), "the rule follows the headless paragraph")
	require.Less(t, strings.Index(loop, rule), strings.Index(loop, running), "the rule comes before the running-child paragraph")
}

// The headless paragraph states what the background-child harbor probe
// recorded: headless Claude Code stopped a background child about ten
// minutes after the main agent ended its turn, and no completion notice woke
// the session. That outcome, not being told no one answers, is the reason
// children stay in the foreground. The old, unrecorded claim is retired.
func TestPlanEpicSkillGroundsTheHeadlessRuleInTheProbeOutcome(t *testing.T) {
	skill := installedPlanEpicSkill(t)
	loop := flat(section(t, skill, "# Step 2: The loop"))

	requirePhrases(t, "The loop", loop,
		"**In a headless session, keep every child inside your turn.**",
		"Being told that no one will answer is not on its own a reason to hold children in your turn",
		"the reason is what a headless session does to a background child once your turn ends.",
		"Headless Claude Code stopped one about ten minutes after the main agent ended its turn",
		"its completion notice never woke the session",
		"recorded on 2026-10-24 with Claude Code 2.1.310 by the background-child harbor probe",
		"So instead of starting children in the background, start the ready specs as foreground sub-agents in a single message",
	)

	for _, old := range []string{
		"headless Claude Code stops one after ten minutes",
		"may be stopped before it finishes",
	} {
		require.NotContainsf(t, skill, old, "the retired headless wording %q must be gone", old)
	}
}

// A child's hand-back must travel the way its agent returns a child's result:
// a Bob subtask returns to its parent only through end_subtask, so a child that
// just ends its turn with a message hangs the run (#92). The orchestrator runs
// children one at a time when its agent cannot run them side by side.
func TestPlanEpicSkillHandsBackThroughTheAgentsResultChannel(t *testing.T) {
	skill := installedPlanEpicSkill(t)

	contract := flat(section(t, skill, "## The hand-back contract"))
	requirePhrases(t, "The hand-back contract", contract,
		"The hand-back is the child's result, so it travels the way its agent returns a child's result to you.",
		"A child your agent runs as a subtask with a tool that ends it, such as IBM Bob's `end_subtask`, hands back by calling that tool with the whole hand-back as its summary.",
		"A subtask that only ends its turn with a message never returns to you, and the run hangs waiting for it, so the child prompt must say this.",
	)

	loop := flat(section(t, skill, "# Step 2: The loop"))
	requirePhrases(t, "The loop", loop,
		"If your agent runs only one child at a time",
		"start the ready specs one after another instead. Nothing else in the loop changes.",
	)
}
