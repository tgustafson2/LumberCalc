import { Link, useRouter } from "@tanstack/react-router";
import { FailedResult } from "../failed-result";
import { SignedInHeader } from "../signed-in-header";
import { EditorCanvas } from "./canvas";
import type { EditorModel } from "./model";

export function EditorPage(props: { readonly model: EditorModel }) {
  const router = useRouter();
  if (props.model.kind === "absent") {
    return (
      <main>
        <SignedInHeader title="Design not found" />
        <Link to="/designs">All designs</Link>
      </main>
    );
  }
  if (props.model.kind !== "ready") {
    return <FailedResult result={props.model} onRetry={() => router.invalidate()} />;
  }
  const design = props.model.design;
  return (
    <main>
      <SignedInHeader title={design.name} />
      <Link to="/designs/$designId" params={{ designId: design.id }}>
        Design
      </Link>
      <EditorCanvas />
    </main>
  );
}
