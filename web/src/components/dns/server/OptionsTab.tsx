// All options: every option of BIND's options block and every top-level
// statement, set or unset, from BIND's settings catalog. The ones the other
// tabs own say where they are set.
import { OptionsEditor } from "../OptionsEditor";
import { Section, type TabProps } from "./common";

export function OptionsTab({ plan, set, ro, problems }: TabProps) {
  return (
    <>
      <Section
        title="Options block"
        description="Every option of named.conf.options: rate limits, cache sizes, timeouts, response policy and the rest. The options the other sections set link to them."
        flush
      >
        <OptionsEditor
          scope="options"
          value={plan.server.extra}
          path="server.extra"
          problems={problems}
          disabled={ro}
          onChange={(v) =>
            set((p) => {
              if (v.length) p.server.extra = v;
              else delete p.server.extra;
            })
          }
        />
      </Section>
      <Section
        title="Top-level statements"
        description="Statements outside the options block (server, trust-anchors, tls, http, controls, remote-servers, ...), written after it. Each value is the statement's text after its name."
        flush
      >
        <OptionsEditor
          scope="top"
          value={plan.server.statements}
          path="server.statements"
          problems={problems}
          disabled={ro}
          onChange={(v) =>
            set((p) => {
              if (v.length) p.server.statements = v;
              else delete p.server.statements;
            })
          }
        />
      </Section>
    </>
  );
}
