# Never use Mermaid diagrams

Do not use Mermaid in any Spektacular document: design documents, specs,
plans, README and docs pages, PR descriptions, or published pages. The
maintainer strongly dislikes rendered Mermaid and has ruled it out.

- In a Markdown document, draw each diagram as a standalone SVG file stored
  beside the document (for a design, through `spektacular design write`), and
  reference it with an image link. Give each SVG its own colours for light and
  dark (`prefers-color-scheme`), a solid background and system fonts, so it
  renders on GitHub.
- On an HTML page, draw diagrams by hand as inline SVG.
- Plain-text box-drawing diagrams are acceptable only in chat drafts.
