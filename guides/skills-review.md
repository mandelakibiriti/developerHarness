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

Each skill's Copy command in the Learn tab is one line, for example (on a machine with only Claude Code):

```
env DISABLE_TELEMETRY=1 npx -y skills@1.12.2 add wheresryan22/anatomy@1482e8469b0a9e0d8cc18ea2740a01423d29ae80 --skill anatomy -g -a claude-code -y
```

- **skills@1.12.2** is the skills CLI from Vercel Labs (MIT), pinned so a new release cannot change what runs. It needs Node 22.20 or newer.
- **owner/repo@<40-character commit>** installs the exact commit that was reviewed. A later change upstream cannot reach you; to update, change the pin in the catalog after reading the diff.
- **DISABLE_TELEMETRY=1** turns off the CLI's anonymous usage telemetry and its security-audit requests.
- **-g -a <agents>** installs user-wide for every coding agent the hub finds installed (for example `-a claude-code codex opencode`), each in the folder that agent reads skills from. With none found it is `-a claude-code`.

To see which pins have moved upstream, press Check for updates on the Overview or the Hub page (the harness also checks weekly), or run `harness hub updates`. Each update has a Copy update command and a link to the diff; nothing changes until you run it. Move a pin only after reading its diff (see the README, Keeping pinned installs current).

The CLI is code from npm that runs with your permissions; it was chosen over a plain git clone because it pins the same way, supports many agents and keeps the command short. Its own source has not been reviewed here.

## Not recommended

These three are no longer listed in the Learn tab. tinycharts and forma were considered for the remote command center; see [command-center-plan.md](command-center-plan.md).


- **tinycharts**: the licence forbids commercial use and the README calls it a fan-made clone of another person's design. SeeCode covers state diagrams.
- **animation-skills**: makes video, not a page, and its audio step spends money.
- **forma**: a Rust program, not a skill, and GPL-3.0. Only worth it for a geometry craft.
