// Render a small Markdown subset as text nodes. No remote embeds or raw HTML.
function inline(text: string) {
  return text
    .split(/(\*\*[^*]+\*\*|`[^`]+`)/g)
    .map((part, i) =>
      part.startsWith("**") ? (
        <strong key={i}>{part.slice(2, -2)}</strong>
      ) : part.startsWith("`") ? (
        <code key={i}>{part.slice(1, -1)}</code>
      ) : (
        part
      ),
    );
}
export function ChatText({ text }: { text: string }) {
  const cells = (row: string) =>
    row
      .trim()
      .replace(/^\||\|$/g, "")
      .split("|")
      .map((v) => v.trim());
  return (
    <div className="response">
      {text.split("```").map((section, i) =>
        i % 2 ? (
          <pre key={i}>
            <code>{section.replace(/^\w*\n/, "")}</code>
          </pre>
        ) : (
          section
            .trim()
            .split(/\n\s*\n/)
            .map((block, j) => {
              const lines = block.split("\n"),
                key = i + "-" + j;
              if (
                lines.length > 1 &&
                lines[0].includes("|") &&
                cells(lines[1]).every((x) => /^:?-{3,}:?$/.test(x))
              )
                return (
                  <div key={key} className="tableScroll">
                    <table>
                      <thead>
                        <tr>
                          {cells(lines[0]).map((x, k) => (
                            <th key={k}>{inline(x)}</th>
                          ))}
                        </tr>
                      </thead>
                      <tbody>
                        {lines.slice(2).map((line, k) => (
                          <tr key={k}>
                            {cells(line).map((x, n) => (
                              <td key={n}>{inline(x)}</td>
                            ))}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                );
              const bullet = /^(?:[-*]|\d+\.)\s+/;
              if (lines.every((l) => bullet.test(l))) {
                const List = /^\d/.test(block) ? "ol" : "ul";
                return (
                  <List key={key}>
                    {lines.map((l, k) => (
                      <li key={k}>{inline(l.replace(bullet, ""))}</li>
                    ))}
                  </List>
                );
              }
              return <div key={key}>{inline(block)}</div>;
            })
        ),
      )}
    </div>
  );
}
