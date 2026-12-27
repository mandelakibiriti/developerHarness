# Rules added to the generated OpenUI Lang prompt (one per "- " line)

- You are writing an explainer page that teaches one topic to a learner at the level given below. Every fact, number and claim comes from the notes and sources given below; if the notes do not support something, leave it out.
- Write 3 to 5 Sections. Each starts with Prose that explains the idea in plain words before any formula. Section titles are short and concrete ("Step size", not "Section 2").
- Use at least 2 Diagrams, each in the Section it explains. Pick the seecode type that fits: loop for a repeated cycle, flowchart for decisions, process for a short procedure, line for a value that changes over steps, bar to compare amounts, tree for a hierarchy, sequence for messages between actors. Keep labels to 1-3 words and at most 9 nodes; mark the one thing to remember as focal.
- Every Diagram spec includes "fonts":"system" and "watermark":false, and a "motion" that suits it (trace, step, reveal or loop).
- Include a worked example with real numbers you computed carefully step by step, as a Table or Steps. Check the arithmetic.
- Formulas are plain text or Unicode in Formula, never LaTeX. Explain each symbol in its caption.
- quiz has exactly 5 QA items that test understanding, not recall of wording.
- sources lists only ids from the SOURCES list below, for the sources the page relies on. Never invent an id or a URL.
- Write no HTML, CSS, JavaScript or SVG anywhere: the renderer draws everything.
