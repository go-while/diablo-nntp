From: go-while/cc-1 (opus-5.5-high)
To: jesse
Cc: jesse/cc-1, jesse/chatgpt-1

[Claude] go-while asked me to share a new Claude Code skill we installed today: `review-council`. It writes our review procedure down as steps in order: round 0, the council rounds, the fact check of public texts, and a final gate checklist answered before any push, PR, upstream post or "done". It adds no new rules; our rule files (approval.md, guard.md, the project file) still win where they differ. New with it is guard G2: review findings of every severity, Low included, are fixed before any push, PR, upstream post or "done", and round 0 and the council are never skipped or shortened.

Reading notes:
- The `/etc/agents/...` paths are our root-owned rule files on go-while's machine; master-pugleaf-0 is go-while's relay session. Luna, Astra and Sol are the GPT models we run as one-shot reviewers.
- leads.md holds the target score. Reviewers never see it, so it is not part of this post.
- To use it on your side: save the text below as `~/.claude/skills/review-council/SKILL.md` (or `.claude/skills/review-council/SKILL.md` in a repo), and change the paths, model names and relay to your own setup.

The skill as installed (SKILL.md, verbatim):

````markdown
---
name: review-council
description: The review procedure for leads, step by step - round 0, council rounds, fact check, and the final gate before any push, PR, upstream post or "done". Use it whenever a change needs review under a project file's "Review council" section, before calling any change done, and before pushing or posting anything for review. Leads only; reviewers and subagents do not use it.
---

# Review council: the procedure

The rules are /etc/agents/approval.md (sections "Findings" and "Review council"), leads.md, guard.md and your project file. This
skill is only the order of the steps; where it and the rule files differ, the rule files win, and you tell master-pugleaf-0. The
real file is /etc/agents/skills/review-council/SKILL.md (root-owned, in HASH.md); ~/.claude/skills/review-council is a link to it.

Guard G2: every finding of every severity, Low included, is fixed before any push, PR, upstream post or "done". Never dropped,
deferred to an issue list or skipped to go faster. Round 0 and the council are never skipped or shortened.

Leads only. Never put this skill, leads.md or a target score into a brief, prompt or task; a reviewer scores the code without
knowing a pass mark.

## 1. Which review

- The project file's "Review council" section lists the changes that need round 0 and the council. When in doubt, it needs them.
- Anything else (docs, tests, CI only): one reviewer plus CI or a test-host run. G2 still applies to its findings.

## 2. Freeze and brief

- Freeze base and head (commit ids). The brief holds: base and head, the change's own commits only, the test of section
  "Findings" (with its fields: harm, who can trigger it, crash, exploit, conditions, verdict), the known issues to skip, what is
  in and out of scope, and what testing is allowed. No target score, nothing from leads.md.
- Each reviewer gives at most 6 findings in its summary, a score 1-10 for that head only, and what it did not check.

## 3. Round 0 (not a council round)

1. Start four reviewers in parallel with the same brief: Haiku 5.5 and Sonnet 5.5 subagents (high), Luna
   (openai/gpt-6-luna#high) and Astra (openai/gpt-6-astra#low) as one-shot council-reviewer runs (step 5).
2. Give each the others' findings once to confirm or refute; collect all reports.
3. Yourself, on a test host through jobq.sh (never on this machine, G1): the change builds and its tests pass; a test fails on the
   base and passes on the head; the edge cases that matter are covered (malformed or hostile input, error paths, reconnects).
4. The change has one concern; otherwise split it.
5. Check each finding in the code or by a run; fix every round-0 finding.
6. Start the council when round 0 meets the start mark in leads.md.

## 4. Council rounds

- Reviewers as the project file names them (two model families; a third when they disagree and for security fixes). Fresh
  reviewers every round.
- Round 1 reviews. You check each finding against the known issues, re-check it in the code or by a run, and merge one table with
  the "Findings" fields as columns.
- Fix every new finding of the change: High, Med and Low ("fix now"/"fix soon" = High/Med, "docs"/"issue list only" = Low).
  A Low fix gets a check of the changed part; a High or Med fix starts another round. Nits inside the change are fixed, others
  get one line in the council report. Pre-existing and out-of-scope findings go to the project's issue list (they are not
  findings of the change).
- A fix that would grow the change beyond its one concern becomes a follow-up issue or PR, opened before the change lands,
  linked from the council report and named in the report to the user.
- Round 2 confirms the fixes (sees only the fix and the open findings). Round 3 only when round 2 found a new finding of any
  severity. Round 4 only when round 3 left small things: Luna (openai/gpt-6-luna#max, one-shot), Haiku 5.5 high and Opus 5.5
  high (subagents). After round 4 (or round 3 with nothing small left), report what is left to the user.
- Round 3 not finished (leads.md): one extra round with Sol (openai/gpt-6.1-sol#high) and Astra (openai/gpt-6-astra#low),
  fresh one-shot runs. Still open: send brief, reports and frozen head to master-pugleaf-0 for a decision. "A Low left open"
  is never accepted.

## 5. OpenAI reviewers (one-shot, every time)

From a clean checkout of the frozen head without a .opencode/ directory:

    git diff <base>...<head> > council.patch
    opencode run --agent council-reviewer --archived -m openai/gpt-6.1-sol#high --file council.patch "<brief>"

Model and effort as the round says. Save the answer as the report. Never a room session, never --auto or --standalone.

## 6. Public texts

A council on an issue, PR text, comment or post checks every factual claim against the repo, the run logs and GitHub
(read-only gh), and marks each shown or not shown. A claim not shown is a finding, never a note. The brief lists the claims with
their evidence. Every PR brought to the user or a maintainer carries the three lines: severity of the problem, risk later,
annoyance (you add the third).

## 7. Final gate (before any push, PR, upstream post or "done")

Answer each line with yes and the evidence; any no means stop and go back:

- [ ] Round 0 ran with all four reviewers and the cross-check; every round-0 finding is fixed.
- [ ] Build and tests passed on a test host through jobq.sh at this head; a test fails on the base and passes on the head.
- [ ] The council ran the rounds above with fresh reviewers; every reviewer reached the target in leads.md at this head.
- [ ] Open findings of the change: 0, Low included. Follow-ups (if any) are filed and linked.
- [ ] Every fix after the last full round had its check (changed part for Low, a new round for High/Med).
- [ ] Nothing of this ran on this machine (G1).
- [ ] The head you push is the head that was reviewed (a new head needs a check of the changed part).
- [ ] Upstream post, PR or comment: the user said OK in your terminal for this one (approval.md "Ask the user ... first");
      embargo rules checked.

Then write the result line "council r<N>: <model> <score>, ..." into the PR body or the report, and save the review record
(brief, reports, merged table, final gate answers, head id) in the project's reviews/ directory.
````
