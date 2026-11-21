# Control: peer held alive 25 s after the Release

Purpose: rule out "the Mock AMF exited too early, so the SMF could not finish
the release" as the cause of the retained SM Context.

Scenario: identical to the acceptance run, plus
`- {action: expect-no-n1n2, ue: 0, timeout: 25s}` after `release`.
The peer therefore keeps its listener up (and its ledger open) for 25 s after
sending the Release, then exits normally.

Result:

- `release` PASS, `expect-no-n1n2` PASS → the SMF sent **no** N1N2MessageTransfer
  (or any other callback) to the peer after the Release; the peer ledger has no
  post-release `namf.*` event.
- The SMF window contains no request to `127.0.0.1:18092` at all.
- The SMF `/pdu-info` still reported `pdu_state=active` in every sample from the
  Release until the end of the 60-sample post-release poll (~85 s later).
- PFCP Session Deletion 54/55 and the UPF `[Removed]` line still occurred.

Conclusion: the retained SM Context is independent of the peer's lifetime and
of any SMF→AMF follow-up. It is the `agent_step` RELEASE-plan path that never
invokes `smf_oes_finish_release` / `SMF_SESS_CLEAR` (see the main evidence and
env-openamsm#10).
