// markdown.js escapes everything before it adds tags, so published text cannot inject HTML.
for (const el of document.querySelectorAll('.md')) el.innerHTML = window.Markdown.render(el.textContent);
