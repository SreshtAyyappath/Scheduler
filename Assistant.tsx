import { useEffect, useRef, useState } from "react";
import { ChatText } from "./ChatText";
import { ArrowUp, X, Copy, Expand, Shrink, Plus, Square } from "lucide-react";
import type { State } from "./model";
import type { Run } from "./forms";

export function Assistant({
  s,
  run,
  busy,
  close,
  stop,
  sending,
  send,
  local,
  review,
}: {
  s: State;
  run: Run;
  busy: boolean;
  close: () => void;
  stop?: () => void;
  sending: string;
  send: (text: string) => Promise<boolean>;
  local: boolean;
  review: () => void;
}) {
  const [message, set] = useState(""),
    [id, edit] = useState(""),
    [note, write] = useState(""),
    [kind, choose] = useState("Preference");
  const [wide, expand] = useState(false),
    [failed, retry] = useState(false),
    [copied, copy] = useState(-1);
  const follow = useRef(true);
  const log = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (log.current && follow.current)
      log.current.scrollTop = log.current.scrollHeight;
  }, [s.Messages, !!stop]);
  const clear = () => {
    edit("");
    write("");
    choose("Preference");
  };
  return (
    <section
      className={wide ? "assistant expanded" : "assistant"}
      aria-label="Planning assistant"
    >
      <div className="row">
        <h2>Assistant</h2>
        <span />
        {local ? "Local" : "OpenAI"}
        <button
          type="button"
          aria-label="New conversation"
          disabled={busy || !s.Messages?.length || !!message}
          onClick={() => run("memory", { Service: "new_chat", ID: "" })}
        >
          <Plus />
        </button>
        <button
          type="button"
          aria-label={wide ? "Shrink assistant" : "Expand assistant"}
          onClick={() => expand(!wide)}
        >
          {wide ? <Shrink /> : <Expand />}
        </button>
        <button aria-label="Close assistant" onClick={close}>
          <X />
        </button>
      </div>
      {Object.keys(s.Threads || {}).length > 0 && (
        <select
          aria-label="Conversation history"
          value=""
          disabled={busy || !!message}
          onChange={(e) => {
            follow.current = true;
            run("memory", { Service: "resume_chat", ID: e.target.value });
          }}
        >
          <option disabled value="">
            Previous conversations
          </option>
          {Object.entries(s.Threads).map(([id, title]) => (
            <option key={id} value={id}>
              {title}
            </option>
          ))}
        </select>
      )}
      <details>
        <summary>Memory · {s.Memories?.length || 0}</summary>
        <p>
          Only save notes you want used in future plans. Use calendar settings
          for hard limits.
        </p>
        {s.Memories?.map((m) => (
          <div className="row" key={m.ID}>
            <button
              onClick={() => {
                edit(m.ID);
                write(m.Text);
                choose(m.Kind);
              }}
            >
              {m.Kind} · {m.Text}
            </button>
            <span />
            <button
              className="danger"
              disabled={busy}
              onClick={async () => {
                if (await run("memory", { Service: "delete", ID: m.ID }))
                  clear();
              }}
            >
              Delete
            </button>
          </div>
        ))}
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (await run("memory", { ID: id, Service: kind, Prompt: note }))
              clear();
          }}
        >
          <label>
            Type
            <select value={kind} onChange={(e) => choose(e.target.value)}>
              {["Preference", "Routine", "Observation"].map((t) => (
                <option key={t}>{t}</option>
              ))}
            </select>
          </label>
          <label>
            Note
            <textarea
              required
              maxLength={500}
              value={note}
              onChange={(e) => write(e.target.value)}
            />
          </label>
          <button disabled={busy} className="outline">
            {id ? "Update memory" : "Save memory"}
          </button>
        </form>
        <button
          className="danger"
          disabled={busy}
          onClick={() => run("memory", { Service: "clear_history", ID: "" })}
        >
          Clear conversation
        </button>
      </details>
      <div
        className="turns"
        ref={log}
        role="log"
        onScroll={(e) => {
          const el = e.currentTarget;
          follow.current =
            el.scrollHeight - el.scrollTop - el.clientHeight < 50;
        }}
      >
        {!s.Messages?.length && (
          <p>
            What’s changed today? Tell me what you need, or ask when you’re
            free.
          </p>
        )}
        {s.Messages?.map((m, i) => (
          <article key={i}>
            <p>{m.Question}</p>
            <ChatText text={m.Answer} />
            <div className="row">
              <button
                type="button"
                aria-label="Copy response"
                onClick={async () => {
                  try {
                    await navigator.clipboard.writeText(m.Answer);
                    copy(i);
                    setTimeout(() => copy(-1), 1400);
                  } catch {
                    copy(-2);
                  }
                }}
              >
                {copied === i ? (
                  "Copied"
                ) : copied === -2 ? (
                  "Select text"
                ) : (
                  <Copy size={14} />
                )}
              </button>
              {m.Changes?.length && m.Revision === s.Version && s.Undo ? (
                <button disabled={busy} onClick={() => run("undo")}>
                  Undo
                </button>
              ) : null}
              {m.Tools?.length || m.Changes?.length ? (
                <details>
                  <summary>Activity</summary>
                  {[...(m.Tools ?? []), ...(m.Changes ?? [])].map((tool, k) => (
                    <small key={k}>
                      {tool}
                      <br />
                    </small>
                  ))}
                </details>
              ) : null}
            </div>
          </article>
        ))}
        {stop && (message || sending) && (
          <article>
            <p>{message || sending}</p>
          </article>
        )}
        {busy && <p role="status">{stop ? "Thinking…" : "Saving…"}</p>}
      </div>
      {s.Draft ? (
        <button className="outline" onClick={review}>
          {s.Draft.Question ? "Open question" : "Review pending plan"}
        </button>
      ) : (
        <div className="row">
          <small>Calendar · revision {s.Version}</small>
          <span />
          {s.Undo && (
            <button disabled={busy} onClick={() => run("undo")}>
              Undo
            </button>
          )}
          {s.Redo && (
            <button disabled={busy} onClick={() => run("redo")}>
              Redo
            </button>
          )}
        </div>
      )}
      {s.Draft?.Question && <p>{s.Draft.Question}</p>}
      <form
        className="row"
        onSubmit={async (e) => {
          e.preventDefault();
          if (!message.trim() || busy) return;
          follow.current = true;
          const ok = await send(message);
          retry(!ok);
          if (ok) set("");
        }}
      >
        <textarea
          aria-label="Message assistant"
          placeholder="What would you like to change?"
          value={message}
          disabled={busy}
          onChange={(e) => {
            set(e.target.value);
            retry(false);
          }}
          onKeyDown={(e) => {
            if (
              e.key === "Enter" &&
              !e.shiftKey &&
              !e.nativeEvent.isComposing
            ) {
              e.preventDefault();
              e.currentTarget.form?.requestSubmit();
            }
          }}
        />
        {stop ? (
          <button type="button" aria-label="Stop generation" onClick={stop}>
            <Square />
          </button>
        ) : (
          <button
            aria-label={failed ? "Retry message" : "Send message"}
            disabled={busy || !message.trim()}
            className="primary"
          >
            {failed ? "Retry" : <ArrowUp />}
          </button>
        )}
      </form>
      <small>
        Changes apply immediately. Say “preview” to review first.
        {!local &&
          " Usually one paid call. Up to four with lookups and repair."}
      </small>
    </section>
  );
}
