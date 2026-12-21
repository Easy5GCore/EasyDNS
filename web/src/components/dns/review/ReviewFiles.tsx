// The review's files: each file the deployment writes or removes, with its
// status, line counts, what happens to hand edits (Replace my edits / Keep
// my edits feed overwrite) and a diff against the live file. keys.conf
// shows only whether it changes: it never opens and carries no content.
import { lazy, Suspense, useState } from "react";
import { Lock } from "lucide-react";
import { Button, Card, CardHeader, Dialog, Spinner, Table, Td, Th, Tip } from "@/components/ui";
import { cn } from "@/lib/utils";
import { EDITS_TERMS, FILE_STATUS_TERMS, STATE_TERMS, type FileRow, type PreviewView } from "@/lib/dnsreview";
import { ShowMore, TermBadge } from "./parts";

const DiffViewer = lazy(() => import("@/components/monaco/editors").then((m) => ({ default: m.DiffViewer })));

export function ReviewFiles({
  view,
  overwrite,
  onToggleOverwrite,
  busy,
}: {
  view: PreviewView;
  overwrite: readonly string[];
  onToggleOverwrite: (path: string) => void;
  busy?: boolean;
}) {
  const [all, setAll] = useState(false);
  const [open, setOpen] = useState<FileRow>();
  const { counts } = view;
  const shown = all ? view.files : view.changedFiles;
  return (
    <Card>
      <CardHeader
        title="Files"
        description={`${counts.new} new · ${counts.changed} changed · ${counts.unchanged} unchanged${counts.delete ? ` · ${counts.delete} removed` : ""}. Click a file to compare it with the file on the host now. The current files are kept and put back if the deployment fails.`}
      />
      {shown.length > 0 && (
        <Table>
          <thead>
            <tr>
              <Th>File</Th>
              <Th>Status</Th>
              <Th className="text-right">
                <Tip content={STATE_TERMS.lines.help}>
                  <span className="cursor-help">Lines</span>
                </Tip>
              </Th>
            </tr>
          </thead>
          <tbody>
            {shown.map((f) => {
              const canOpen = !f.secret && !!f.diff;
              return (
                <tr
                  key={f.path}
                  className={cn("align-top", canOpen && "cursor-pointer hover:bg-surface-2")}
                  onClick={canOpen ? () => setOpen(f) : undefined}
                >
                  <Td>
                    <div className="flex items-center gap-1.5">
                      {f.secret && <Lock className="size-3.5 shrink-0 text-violet" />}
                      <span className="mono text-[12.5px] break-all">{f.path}</span>
                    </div>
                    {f.secret && (
                      <p className="mt-0.5 text-[11.5px] text-fg-muted">
                        The TSIG secrets: written from the secret store, never shown. Only whether the file changes is known here.
                      </p>
                    )}
                    {f.conflicts.length > 0 && (
                      <ul className="mt-1 list-disc pl-4 text-[11.5px] text-err">
                        {f.conflicts.map((c, i) => (
                          <li key={i}>{c}</li>
                        ))}
                      </ul>
                    )}
                    {f.notes.map((n, i) => (
                      <p key={i} className="mt-0.5 text-[11.5px] text-fg-muted">
                        {n}
                      </p>
                    ))}
                  </Td>
                  <Td>
                    <div className="flex flex-wrap items-center gap-1.5">
                      <TermBadge t={FILE_STATUS_TERMS[f.status]} />
                      {f.secret && <TermBadge t={STATE_TERMS.secret} />}
                      {f.edits && <TermBadge t={EDITS_TERMS[f.edits]} />}
                      {f.overwritable && (
                        <Button
                          size="sm"
                          variant="ghost"
                          disabled={busy}
                          onClick={(e) => {
                            e.stopPropagation();
                            onToggleOverwrite(f.path);
                          }}
                        >
                          {overwrite.includes(f.path) ? "Keep my edits" : "Replace my edits"}
                        </Button>
                      )}
                    </div>
                  </Td>
                  <Td className="text-right text-[12px] whitespace-nowrap tabular-nums">
                    {f.secret || f.status === "unchanged" ? (
                      <span className="text-fg-subtle">—</span>
                    ) : (
                      <>
                        <span className="text-ok">+{f.added}</span> <span className="text-err">−{f.removed}</span>
                      </>
                    )}
                  </Td>
                </tr>
              );
            })}
          </tbody>
        </Table>
      )}
      {view.changedFiles.length === 0 && !all && (
        <p className="px-4 py-3 text-[12.5px] text-fg-muted">No file changes: every file on the host already matches the draft.</p>
      )}
      <ShowMore
        open={all}
        onToggle={() => setAll((v) => !v)}
        more={`Show the ${counts.unchanged} unchanged ${counts.unchanged === 1 ? "file" : "files"}`}
        less="Show only the files that change"
        hidden={counts.unchanged === 0}
      />
      <Dialog
        open={!!open}
        onOpenChange={(v) => !v && setOpen(undefined)}
        title={open?.path}
        description={open ? `${FILE_STATUS_TERMS[open.status].label}: the file on the host now (left) and what the deployment writes (right).` : undefined}
        full
      >
        {open?.diff && !open.secret && (
          <div className="h-[70vh]">
            <Suspense fallback={<Spinner />}>
              <DiffViewer original={open.diff.original} modified={open.diff.modified} language={open.diff.language} path={open.path} />
            </Suspense>
          </div>
        )}
      </Dialog>
    </Card>
  );
}
