{{! Appended by stepkit.WriteStepResult to every step of an orchestrated workflow. Do not include it from a step template. }}
## Running under an orchestrator

This run was started by an epic orchestrator, which drives several specs at once and is the only one that talks to the user. Do not ask the user anything yourself:

- **Every hand-back is your result, returned the way your agent returns a child's result.** If your agent runs you as a subtask with a tool that ends it and hands its result back, such as IBM Bob's `end_subtask`, call that tool with the whole hand-back as its summary. A subtask that only ends its turn with a message never returns to the orchestrator, and the whole run hangs waiting for it. Otherwise, the hand-back is your final message.
- **Wherever this step says to STOP, to ask the user, or to report to the user**, hand it back instead. End your turn with a final message whose first line is exactly `QUESTION: {{plan_name}}`, followed by the question, the options, and the default you recommend. Then wait: the orchestrator answers with the user's decision, and you carry on from this step. If handing back ended your run, the orchestrator starts a fresh agent with the answer, and it resumes from this step.
- Only a genuine open question earns a hand-back: a stop this step defines, or a decision with no reasonable default. Settle everything else yourself and record it as an assumption, so the user can review it at the end.
- **If the run cannot go on at all**, end with a final message whose first line is exactly `FAILED: {{plan_name}}`, followed by the step you reached and the reason.
- Never ask whether to continue between tasks. Write durable knowledge yourself through the `spek-knowledge` skill, and list each entry you wrote (tier, store, path, why) in your closing summary.
