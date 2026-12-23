# Explainer skills: review

These eight third-party skills were reviewed on 2026-12-22 to decide which the harness recommends for the learning workflow. Each is code from a stranger, so the review read each skill file and package manifest and searched all the scripts for process execution, network calls and writes outside the project. It is a pattern search plus reading, not a line-by-line audit. Nothing from any repository was run.

## Verdicts

| Skill | Repository | Pinned commit | Installable here | What to know |
|---|---|---|---|---|
| SeeCode | Aryanutkarsh/SeeCode | `99252b42731e` | yes | MIT. Used for architecture diagrams in both workflows. Exports start a local Chrome; it can fetch web fonts and, if you give it a brand URL, that page. Keeps settings in ~/.seecode. |
| Anatomy | wheresryan22/anatomy | `1482e8469b0a` | yes | MIT. Needs Node 20.10+ and Chrome for its checks; runs headless Chrome on 127.0.0.1 only. |
| Anima | Garinmckayl/anima | `688e6b611868` | yes | MIT. For the medicine craft. Educational schematics, not medical advice: keep a disclaimer on every page. fetch-protein.mjs downloads protein structure data when asked. |
| Teardown | elvarofficial/teardown | `a91262ac1109` | yes | MIT. First use runs npm install and downloads Chromium for Playwright (a few hundred MB). Heaviest of the set. |
| Factory | AirsupHQ/factory-skill | `9fde7554e6a3` | yes | MIT (the LICENSE file; GitHub's summary shows none). Good for teaching queues and throughput, and for picturing the software factory's own pipeline. |
| Tinycharts | tunglt1810/tinycharts | `–` | no | Not recommended by default. Its licence is PolyForm Noncommercial 1.0.0, and its README says it is a fan-made clone of April Zhu's tinycharts. Needs bun and two small npm packages (pele, cozy) I have not reviewed. Use SeeCode for state diagrams. |
| Animation skills | madhavsomani/animation-skills | `–` | no | Not recommended by default. Output is video, not a page. The audio scripts call a paid text-to-speech API with an API key and voice cloning. |
| Forma | Maathony/forma-rust-blender- | `–` | no | Not a skill: a Rust program under GPL-3.0 that you would build with cargo. Only worth adding for a geometry or robotics craft. Not reviewed in depth. |

## What the review looked for

- **Running other programs.** anatomy, anima, SeeCode and tinycharts start a local headless Chrome and talk to it on 127.0.0.1 to take screenshots and exports. teardown and factory run local scripts to record video. The search found no network calls in any of these.
- **Network calls.** SeeCode fetches web fonts and, if you give it a brand URL, that page. anima can download protein structure data. tinycharts fetches logos. animation-skills calls a paid text-to-speech API with a key and voice cloning.
- **Files outside the project.** SeeCode keeps settings in ~/.seecode. The Chrome-driving scripts read Playwright's browser cache in your home folder. The search found nothing else.
- **Install-time code.** None of the five recommended skills has an install hook. teardown asks for npm install and a Chromium download on first use, which is a decision for that moment.
- **Licences.** MIT for anatomy, anima, teardown, SeeCode and factory (GitHub's summary for factory shows no licence, but the LICENSE file is MIT). tinycharts is PolyForm Noncommercial 1.0.0. forma is GPL-3.0.

## How a skill is installed

The Install button shows four commands and runs them only after you approve: make the folders, clone the repository without checking it out, check out one exact commit, and link the skill folder into ~/.claude/skills/<name>. The commit is fixed in the catalog, so a later change upstream cannot reach you. To update, change the pin after reading the diff.

Not tested: whether Claude Code follows a symlinked skill folder. If it does not, copy the folder instead.

## Not recommended

- **tinycharts**: the licence forbids commercial use and the README calls it a fan-made clone of another person's design. SeeCode covers state diagrams.
- **animation-skills**: makes video, not a page, and its audio step spends money.
- **forma**: a Rust program, not a skill, and GPL-3.0. Only worth it for a geometry craft.
