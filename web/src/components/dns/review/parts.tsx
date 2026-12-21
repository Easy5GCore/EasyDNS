// Small parts of the review and status views: an explained badge, the
// footer that unfolds the rest of a long list, a check's command with every
// word explained, and a serial.
import { Fragment } from "react";
import { Tip } from "@/components/ui";
import { Explained } from "@/components/dns/parts";
import { checkTokens, type ToneTerm } from "@/lib/dnsreview";

/** TermBadge is a badge whose tooltip explains it. */
export function TermBadge({ t, className }: { t: ToneTerm; className?: string }) {
  return <Explained term={t} raw={t.label} tone={t.tone} className={className} />;
}

/** ShowMore is the footer link that unfolds the rest of a long list. */
export function ShowMore({
  open,
  onToggle,
  more,
  less,
  hidden,
}: {
  open: boolean;
  onToggle: () => void;
  more: string;
  less: string;
  hidden?: boolean;
}) {
  if (hidden) return null;
  return (
    <div className="border-t border-line px-4 py-2">
      <button type="button" className="text-[12.5px] text-accent hover:underline" onClick={onToggle}>
        {open ? less : more}
      </button>
    </div>
  );
}

/** CheckCommand shows a check's command; each word explains itself. */
export function CheckCommand({ command }: { command: string }) {
  return (
    <span className="mono text-[12.5px]">
      {checkTokens(command).map((t, i) => (
        <Fragment key={i}>
          {i > 0 && " "}
          <Tip content={t.help}>
            <span className="cursor-help underline decoration-line-strong decoration-dotted underline-offset-2">{t.text}</span>
          </Tip>
        </Fragment>
      ))}
    </span>
  );
}

/** Serial shows a zone serial (0: none yet). */
export function Serial({ n, none = "none" }: { n?: number; none?: string }) {
  return n ? <span className="mono tabular-nums">{n}</span> : <span className="text-fg-subtle">{none}</span>;
}
