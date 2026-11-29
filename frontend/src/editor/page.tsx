import { useState } from "react";
import { Link, useRouter } from "@tanstack/react-router";
import type { Design } from "../api";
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
  return <DesignEditor design={props.model.design} />;
}

function DesignEditor(props: { readonly design: Design }) {
  const { design } = props;
  const [loaded, setLoaded] = useState({ id: design.id, version: design.version });
  const [document, setDocument] = useState(design.document);
  if (loaded.id !== design.id || loaded.version !== design.version) {
    setLoaded({ id: design.id, version: design.version });
    setDocument(design.document);
  }
  return (
    <main>
      <SignedInHeader title={design.name} />
      <Link to="/designs/$designId" params={{ designId: design.id }}>
        Design
      </Link>
      <EditorCanvas document={document} />
    </main>
  );
}
