import { useEffect, useState } from "react";
import { Link, useRouter } from "@tanstack/react-router";
import type { Design, Material, V1Failure } from "../api";
import { FailedResult } from "../failed-result";
import { SignedInHeader } from "../signed-in-header";
import { EditorCanvas, type EditorTool } from "./canvas";
import { scenePieces } from "./scene";
import {
  applyDocumentEdit,
  defaultSnapStepIn,
  parseLengthIn,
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
  const [tool, setTool] = useState<EditorTool>("move");
  const [menu, setMenu] = useState<{ readonly id: string; readonly x: number; readonly y: number } | null>(null);
  const [lengthDraft, setLengthDraft] = useState<string | null>(null);
  if (loaded.id !== design.id || loaded.version !== design.version) {
    setLoaded({ id: design.id, version: design.version });
    setDocument(design.document);
    setSelectedId(null);
    setMenu(null);
    setLengthDraft(null);
  }
  const material = materials.find((item) => item.id === chosenMaterialId) ?? materials[0];
  const canAdd = materialsFailure === null && material !== undefined;
  const pieces = scenePieces(document, materials);
  // A failed materials request makes every piece a placeholder. The page states that failure once.
  const selectedMaterialMissing =
    materialsFailure === null &&
    pieces.some((piece) => piece.id === selectedId && piece.box.kind === "missing-material");
  const selectedPiece = document.pieces.find((piece) => piece.id === selectedId);
  const menuPiece = document.pieces.find((piece) => piece.id === menu?.id);
  const lengthShown = lengthDraft ?? (selectedPiece === undefined ? "" : String(selectedPiece.lengthIn));

  function edit(change: DocumentEdit) {
    setDocument((current) => applyDocumentEdit(current, change));
  }

  function onSelect(id: string | null) {
    setSelectedId(id);
    setLengthDraft(null);
    setMenu(null);
  }

  function onMove(id: string, positionIn: PositionIn) {
    edit({ type: "move-piece", id, positionIn: snapPosition(positionIn, snapStepIn) });
  }

  function onRotate(id: string, rotationDeg: PositionIn) {
    edit({ type: "set-rotation", id, rotationDeg });
  }

  function onLengthCommit(raw: string) {
    if (selectedId === null) {
      return;
    }
    const lengthIn = parseLengthIn(raw);
    setLengthDraft(null);
    if (lengthIn === null || selectedPiece === undefined || lengthIn === selectedPiece.lengthIn) {
      return;
    }
    edit({ type: "set-length", id: selectedId, lengthIn });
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

  useEffect(() => {
    if (menu === null) {
      return;
    }
    function onPointerDown(event: PointerEvent) {
      if (event.target instanceof Element && event.target.closest(".editor-menu") !== null) {
        return;
      }
      setMenu(null);
    }
    window.addEventListener("pointerdown", onPointerDown);
    return () => window.removeEventListener("pointerdown", onPointerDown);
  }, [menu]);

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
      setMenu(null);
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
        <button type="button" aria-pressed={tool === "move"} onClick={() => setTool("move")}>
          Move
        </button>
        <button type="button" aria-pressed={tool === "rotate"} onClick={() => setTool("rotate")}>
          Rotate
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
          tool={tool}
          lengthDraft={lengthShown}
          onLengthDraft={setLengthDraft}
          onLengthCommit={onLengthCommit}
          onSelect={onSelect}
          onMove={onMove}
          onRotate={onRotate}
          onPieceMenu={(id, x, y) => setMenu({ id, x, y })}
        />
        {menuPiece !== undefined && menu !== null && (
          <div className="editor-menu" style={{ left: menu.x, top: menu.y }} role="menu">
            <button
              type="button"
              onClick={() => {
                edit({ type: "delete-piece", id: menuPiece.id });
                setSelectedId(null);
                setMenu(null);
              }}
            >
              Delete
            </button>
            <label>
              Material
              <select
                value={menuPiece.materialId}
                disabled={materialsFailure !== null || materials.length === 0}
                onChange={(event) => {
                  edit({ type: "set-material", id: menuPiece.id, materialId: event.target.value });
                  setMenu(null);
                }}
              >
                {materials.every((item) => item.id !== menuPiece.materialId) && (
                  <option value={menuPiece.materialId}>Missing material</option>
                )}
                {materials.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.name}
                  </option>
                ))}
              </select>
            </label>
          </div>
        )}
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
