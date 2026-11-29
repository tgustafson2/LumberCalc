import { useEffect, useState } from "react";
import { Link, useRouter } from "@tanstack/react-router";
import type { Design, Material, V1Failure } from "../api";
import { FailedResult } from "../failed-result";
import { SignedInHeader } from "../signed-in-header";
import { EditorCanvas } from "./canvas";
import { scenePieces } from "./scene";
import {
  applyDocumentEdit,
  defaultSnapStepIn,
  parseSnapStep,
  pieceAtOrigin,
  snapPosition,
  type DocumentEdit,
  type PositionIn,
} from "./document";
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
  return (
    <DesignEditor
      design={props.model.design}
      materials={props.model.materials}
      materialsFailure={props.model.materialsFailure}
    />
  );
}

function DesignEditor(props: {
  readonly design: Design;
  readonly materials: readonly Material[];
  readonly materialsFailure: V1Failure | null;
}) {
  const { design, materials, materialsFailure } = props;
  const [loaded, setLoaded] = useState({ id: design.id, version: design.version });
  const [document, setDocument] = useState(design.document);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [snapStepIn, setSnapStepIn] = useState(defaultSnapStepIn);
  const [snapDraft, setSnapDraft] = useState(String(defaultSnapStepIn));
  const [chosenMaterialId, setChosenMaterialId] = useState("");
  const [showNominal, setShowNominal] = useState(false);
  if (loaded.id !== design.id || loaded.version !== design.version) {
    setLoaded({ id: design.id, version: design.version });
    setDocument(design.document);
    setSelectedId(null);
  }
  const material = materials.find((item) => item.id === chosenMaterialId) ?? materials[0];
  const canAdd = materialsFailure === null && material !== undefined;
  const pieces = scenePieces(document, materials);
  // A failed materials request makes every piece a placeholder. The page states that failure once.
  const selectedMaterialMissing =
    materialsFailure === null &&
    pieces.some((piece) => piece.id === selectedId && piece.box.kind === "missing-material");
  const selectedPiece = document.pieces.find((piece) => piece.id === selectedId);

  function edit(change: DocumentEdit) {
    setDocument((current) => applyDocumentEdit(current, change));
  }

  function onMove(id: string, positionIn: PositionIn) {
    edit({ type: "move-piece", id, positionIn: snapPosition(positionIn, snapStepIn) });
  }

  function onAdd() {
    if (material === undefined) {
      return;
    }
    const id = crypto.randomUUID();
    const name = material.name.trim() === "" ? "Piece" : material.name;
    edit({ type: "add-piece", piece: pieceAtOrigin({ id, materialId: material.id, name }) });
    setSelectedId(id);
  }

  function onDuplicate() {
    if (selectedId === null) {
      return;
    }
    const newId = crypto.randomUUID();
    edit({ type: "duplicate-piece", id: selectedId, newId, stepIn: snapStepIn });
    setSelectedId(newId);
  }

  function onDelete() {
    if (selectedId === null) {
      return;
    }
    edit({ type: "delete-piece", id: selectedId });
    setSelectedId(null);
  }

  useEffect(() => {
    if (selectedId === null) {
      return;
    }
    const id = selectedId;
    function onKeyDown(event: KeyboardEvent) {
      if (event.key !== "Delete" && event.key !== "Backspace") {
        return;
      }
      if (event.target instanceof HTMLElement && event.target.closest("input, textarea, select") !== null) {
        return;
      }
      event.preventDefault();
      setDocument((current) => applyDocumentEdit(current, { type: "delete-piece", id }));
      setSelectedId(null);
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [selectedId]);

  return (
    <main>
      <SignedInHeader title={design.name} />
      <Link to="/designs/$designId" params={{ designId: design.id }}>
        Design
      </Link>
      {materialsFailure !== null && (
        <p>Materials did not load. Existing pieces can still move. Each box is a placeholder.</p>
      )}
      <div className="editor-tools">
        <label>
          Material{" "}
          <select
            value={material?.id ?? ""}
            disabled={materialsFailure !== null}
            onChange={(event) => setChosenMaterialId(event.target.value)}
          >
            {materials.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name}
              </option>
            ))}
          </select>
        </label>
        <button type="button" disabled={!canAdd} onClick={onAdd}>
          Add piece
        </button>
        <button type="button" disabled={selectedId === null} onClick={onDuplicate}>
          Duplicate
        </button>
        <button type="button" disabled={selectedId === null} onClick={onDelete}>
          Delete
        </button>
        <label>
          Snap (in)
          <input
            inputMode="decimal"
            value={snapDraft}
            onChange={(event) => {
              setSnapDraft(event.target.value);
              const step = parseSnapStep(event.target.value);
              if (step !== null) {
                setSnapStepIn(step);
              }
            }}
            onBlur={() => {
              if (parseSnapStep(snapDraft) === null) {
                setSnapDraft(String(snapStepIn));
              }
            }}
          />
        </label>
        <label>
          <input
            type="checkbox"
            checked={showNominal}
            disabled={materialsFailure !== null}
            onChange={(event) => setShowNominal(event.target.checked)}
          />{" "}
          Show nominal size
        </label>
      </div>
      <div className="editor-stage">
        <EditorCanvas
          pieces={pieces}
          selectedId={selectedId}
          snapStepIn={snapStepIn}
          showNominal={showNominal}
          onSelect={setSelectedId}
          onMove={onMove}
        />
        {selectedMaterialMissing && (
          <p className="editor-notice" role="alert">
            {missingMaterialNotice(selectedPiece?.name)}
          </p>
        )}
      </div>
    </main>
  );
}

function missingMaterialNotice(name: string | undefined): string {
  const label = name === undefined || name.trim() === "" ? "This piece" : name;
  return `The material for ${label} is not in the materials list. The box is a placeholder.`;
}
