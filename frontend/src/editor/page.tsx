import { useEffect, useRef, useState } from "react";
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
  builtPiece,
  pieceAtOrigin,
  snapPosition,
  type DocumentEdit,
  type PositionIn,
} from "./document";
import { BuiltPieceDialog, PieceInspector, PieceMaterialSelect } from "./inspector";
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
  const [builtOpen, setBuiltOpen] = useState(false);
  if (loaded.id !== design.id || loaded.version !== design.version) {
    setLoaded({ id: design.id, version: design.version });
    setDocument(design.document);
    setSelectedId(null);
    setMenu(null);
    setLengthDraft(null);
    setBuiltOpen(false);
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
  const lengthShown = lengthDraft ?? (menuPiece === undefined ? "" : String(menuPiece.lengthIn));
  const menuPieceRef = useRef(menuPiece);
  menuPieceRef.current = menuPiece;

  function edit(change: DocumentEdit) {
    setDocument((current) => applyDocumentEdit(current, change));
  }

  function commitLength(raw: string) {
    const piece = menuPieceRef.current;
    setLengthDraft(null);
    if (piece === undefined) {
      return;
    }
    const lengthIn = parseLengthIn(raw);
    if (lengthIn === null || lengthIn === piece.lengthIn) {
      return;
    }
    edit({ type: "set-length", id: piece.id, lengthIn });
  }

  const commitLengthRef = useRef(commitLength);
  commitLengthRef.current = commitLength;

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

  function onAdd() {
    if (material === undefined) {
      return;
    }
    const id = crypto.randomUUID();
    const name = material.name.trim() === "" ? "Piece" : material.name;
    edit({ type: "add-piece", piece: pieceAtOrigin({ id, materialId: material.id, name }) });
    setSelectedId(id);
  }

  function onAddBuilt() {
    if (material === undefined) {
      return;
    }
    setBuiltOpen(true);
  }

  function onConfirmBuilt(size: { readonly thicknessIn: number; readonly widthIn: number; readonly lengthIn: number }) {
    if (material === undefined) {
      return;
    }
    const id = crypto.randomUUID();
    edit({ type: "add-piece", piece: builtPiece({ id, material, ...size }) });
    setSelectedId(id);
    setBuiltOpen(false);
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
      const field = window.document.querySelector(".editor-menu input[name='length']");
      if (field instanceof HTMLInputElement) {
        commitLengthRef.current(field.value);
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
      {builtOpen && material !== undefined && (
        <BuiltPieceDialog material={material} onAdd={onConfirmBuilt} onCancel={() => setBuiltOpen(false)} />
      )}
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
        <button type="button" disabled={!canAdd} onClick={onAddBuilt}>
          Add built piece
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
      <div className="editor-layout">
        <div className="editor-stage">
          <EditorCanvas
            pieces={pieces}
            selectedId={selectedId}
            snapStepIn={snapStepIn}
            showNominal={showNominal}
            tool={tool}
            onSelect={onSelect}
            onMove={onMove}
            onRotate={onRotate}
            onPieceMenu={(id, x, y) => setMenu({ id, x, y })}
          />
          {menuPiece !== undefined && menu !== null && (
            <div className="editor-menu" style={{ left: menu.x, top: menu.y }} role="menu">
              <form
                onSubmit={(event) => {
                  event.preventDefault();
                  const field = event.currentTarget.elements.namedItem("length");
                  commitLength(field instanceof HTMLInputElement ? field.value : "");
                }}
              >
                <label>
                  Length (in)
                  <input
                    name="length"
                    inputMode="decimal"
                    aria-label="Length (in)"
                    value={lengthShown}
                    onChange={(event) => setLengthDraft(event.target.value)}
                    onBlur={(event) => commitLength(event.currentTarget.value)}
                  />
                </label>
              </form>
              <label>
                Material
                <PieceMaterialSelect
                  materialId={menuPiece.materialId}
                  materials={materials}
                  materialsFailed={materialsFailure !== null}
                  onChange={(materialId) => {
                    edit({ type: "set-material", id: menuPiece.id, materialId });
                    setMenu(null);
                  }}
                />
              </label>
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
            </div>
          )}
          {selectedMaterialMissing && (
            <p className="editor-notice" role="alert">
              {missingMaterialNotice(selectedPiece?.name)}
            </p>
          )}
        </div>
        <PieceInspector
          piece={selectedPiece}
          materials={materials}
          materialsFailed={materialsFailure !== null}
          onEdit={edit}
        />
      </div>
    </main>
  );
}

function missingMaterialNotice(name: string | undefined): string {
  const label = name === undefined || name.trim() === "" ? "This piece" : name;
  return `The material for ${label} is not in the materials list. The box is a placeholder.`;
}
