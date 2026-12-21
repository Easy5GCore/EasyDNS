// The saved draft's problems in the setup wizard: those a step fixes get a
// "Fix in <step>" button, the others a link to the page that fixes them.
import { ProblemList } from "@/components/dns/DnsActionBar";
import type { Plan, PlanProblem } from "@/lib/dnsplan";
import { WIZARD_STEP_TITLES, stepOfField, type WizardStep } from "@/lib/dnswizard";

export function WizardProblems({
  plan,
  problems,
  own,
  goStep,
}: {
  plan?: Plan;
  problems: readonly PlanProblem[];
  own: readonly string[];
  goStep: (s: WizardStep) => void;
}) {
  const seen = new Set<string>();
  const unique = problems.filter((p) => {
    const k = p.field + "\0" + p.message;
    if (seen.has(k)) return false;
    seen.add(k);
    return true;
  });
  const inWizard = unique.filter((p) => stepOfField(p.field, plan, own));
  const elsewhere = unique.filter((p) => !stepOfField(p.field, plan, own));
  return (
    <>
      {inWizard.length > 0 && (
        <ul className="list-disc space-y-0.5 pl-5">
          {inWizard.map((p, i) => {
            const step = stepOfField(p.field, plan, own) as WizardStep;
            return (
              <li key={i}>
                {p.message} <span className="mono text-[11.5px] text-fg-subtle">{p.field}</span>{" "}
                <button type="button" className="text-[12px] text-accent hover:underline" onClick={() => goStep(step)}>
                  Fix in {WIZARD_STEP_TITLES[step]}
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {elsewhere.length > 0 && <ProblemList plan={plan} problems={elsewhere} />}
    </>
  );
}
