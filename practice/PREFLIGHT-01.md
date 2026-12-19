# Preflight 01: toy stage 1 on Windows

Result: **stopped, stage 1 was not dispatched.** Checked 2026-12-19. No human interventions and
no stage 1 tokens. The toy result repository had no commits and no remote.

| Check | Result |
|---|---|
| Four seats exchange `@handle` messages in a separate test room | Works in both directions |
| OpenCode read tool, file outside the folder, deny rule on | Blocked |
| OpenCode shell command naming that file, deny rule on | Blocked |
| OpenCode shell running a script that reads and writes outside the folder, same rules | **Not blocked** |
| `docker ps` from an OpenCode session | Lists every container on the computer |
| Claude Code sandbox on native Windows | Unavailable |
| Docker Sandboxes (`sbx`) | Not installed. The participant guide says OpenCode seats stay on the host |

The rule tests ran in a scratch folder with harmless files.

**Conclusion:** rules in a prompt or in the OpenCode configuration are not a security boundary.
The seats need a computer, VM or user account that holds nothing else of value.
