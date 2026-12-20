# Repository and Branch Guide

On 2026-11-11, the personal repository was renamed from `CyberStrikeAI-personal` to `CyberStrikeAI`. Starting 2026-11-25, this project is maintained and released only in the personal standalone repository and no longer submits PRs to the official upstream.

## Repository Responsibilities

| Repository | Responsibility |
| --- | --- |
| [Sycun/CyberStrikeAI](https://github.com/Sycun/CyberStrikeAI) | Personal maintenance mainline. Daily fixes, optimizations, and documentation are stored, used, and verified here. |
| [Sycun/csai-decouple-refactor](https://github.com/Sycun/csai-decouple-refactor) | Separate architecture experiment line exploring layered decoupling and pluginization; completion status is governed by the code and verification records in that repository. |
| [AIPentest/CyberStrikeAI](https://github.com/AIPentest/CyberStrikeAI) | Official upstream. Both the personal maintenance line and the refactoring line retain the original history, license, and copyright notices. |

The personal mainline and the architecture experiment line evolve separately; not all branches are automatically merged into one release.

## Branch Status (verified during the 2026-11-03 cleanup)

| Branch | Current role | Upstream status and follow-up |
| --- | --- | --- |
| `main` | Personal maintenance default branch | The initial snapshot came from `codex/deep-assessment`; subsequent daily changes are based on this branch. |
| `codex/deep-assessment` | Deep Assessments feature and source of the official PR | [Upstream PR #383](https://github.com/AIPentest/CyberStrikeAI/pull/383) was closed on 2026-11-13; the personal edition has removed this module, and the source branch is kept only for history. |
| `codex/issue-365-word-reports` | Historical branch for single-vulnerability Markdown / Word downloads | [Upstream PR #378](https://github.com/AIPentest/CyberStrikeAI/pull/378) has been merged, and the branch tip is already included in the personal mainline history; kept for archival purposes. |
| `codex/issue-357-proxy-pool` | Proxy pool feature development branch | Integrated into the personal mainline; [upstream PR #381](https://github.com/AIPentest/CyberStrikeAI/pull/381) is pending merge and had merge conflicts at cleanup time. The personal edition has completed compatibility integration; conflicts in the official PR are handled separately. |
| `feat/local-model-context-profile` | Local model context optimization branch | Integrated into the personal mainline; [upstream PR #367](https://github.com/AIPentest/CyberStrikeAI/pull/367) is pending merge and had merge conflicts at cleanup time. The personal edition has completed compatibility integration; conflicts in the official PR are handled separately. |
| `archive/local-main-20261103` | Local `main` before adjusting the personal maintenance workflow | Historical archive; not a source for daily development or deployment. |

The table above is a dated status snapshot; check the corresponding GitHub pages for the latest PR status. Branches and tags are retained for traceability and do not imply that a feature has been integrated or accepted.

## This Personal-Edition Integration (2026-11-03)

The proxy-pool and local-model-context branches have been merged into the personal `main` branch, preserving their respective commit histories. At the time of the merge, custom request headers, Deep Assessments, and Word download features were retained (Deep Assessments was removed on 2026-11-13); context probing reuses channel authentication headers and refuses to follow redirects. This record covers code integration only; runtime acceptance against real models and real targets is tracked separately.

## Verification and Installation

- Task management has restored the v1.8.0 batch queue logic; see [Task Management](zh-CN/task-management.md) for entry points, compatibility, and verification boundaries.
- Existing automated checks and fixture tests do not constitute long-running acceptance against real models or real targets, nor do they prove vulnerability discovery rates or cost advantages.
- When installing the personal maintenance edition, use the clone URL from this repository's README. Update sources for the official and personal repositories must be chosen explicitly; before updating from the personal repository's default branch, evaluate the corresponding commits and runtime data migration.
- Repository cleanup and default-branch changes are not deployments. Update configuration and runtime state for existing installations are managed by each environment.

## Development workflow

`CyberStrikeAI/main` is the personal maintenance baseline. `csai-decouple-refactor` is a separate architecture experiment. This repository is maintained independently and no longer submits PRs to upstream.

The dated table above distinguishes integrated work, pending branches, and historical snapshots. Proxy-pool and local-model changes are integrated into the personal main line; upstream PR integration is tracked separately. Keep existing PR branches and archival refs. Automated checks and fixtures do not establish real-model or real-target acceptance; installation and deployment sources must be selected explicitly.
