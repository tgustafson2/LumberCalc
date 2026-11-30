import { useEffect, useRef, useState } from "react";
import { Link, useRouter } from "@tanstack/react-router";
import type { Design, Material, V1Client, V1Failure } from "../api";
import { FailedResult } from "../failed-result";
import { mutationView } from "../mutation";
import { SignedInHeader } from "../signed-in-header";
import { initialAutosave, isUnsaved, stepAutosave, type AutosaveEvent } from "./autosave";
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
import { saveEditorDocument, type EditorModel } from "./model";

export function EditorPage(props: { readonly model: EditorModel; readonly api: V1Client }) {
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
      api={props.api}
      design={props.model.design}
      materials={props.model.materials}
      materialsFailure={props.model.materialsFailure}
    />
  );
}

function DesignEditor(props: {
  readonly api: V1Client;
  readonly design: Design;
  readonly materials: readonly Material[];
  readonly materialsFailure: V1Failure | null;
}) {
  const { design, materials, materialsFailure } = props;
  const [loaded, setLoaded] = useState({ id: design.id, version: design.version });
  const [document, setDocument] = useState(design.document);
  const [autosave, setAutosave] = useState(() => initialAutosave(design.version));
  const [saveFailure, setSaveFailure] = useState<V1Failure | null>(null);
  const [reloadFailure, setReloadFailure] = useState<V1Failure | null>(null);
  const apiRef = useRef(props.api);
  apiRef.current = props.api;
  const autosaveRef = useRef(autosave);
  const documentRef = useRef(document);
  // The PUT replaces name and description. They come from the last design the server sent.
  const serverRef = useRef<Pick<Design, "id" | "name" | "description">>(design);
  // A loader reset or a reload changes the epoch. A response from an older epoch is dropped.
  const epochRef = useRef(0);
  const timerRef = useRef<number | undefined>(undefined);
  const mountedRef = useRef(true);
  // A debounced edit has no PUT yet. This holds that document until a later effect sends it.
  const leavingSaveRef = useRef<LeavingSave | null>(null);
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
    // The timer belongs to the design that is leaving. Keep its unsaved document for the effect that sends it.
    holdLeavingSave();
    window.clearTimeout(timerRef.current);
    setLoaded({ id: design.id, version: design.version });
    setDocument(design.document);
    setSelectedId(null);
    setMenu(null);
    setLengthDraft(null);
    setBuiltOpen(false);
    epochRef.current += 1;
    documentRef.current = design.document;
    serverRef.current = design;
    autosaveRef.current = initialAutosave(design.version);
    setAutosave(autosaveRef.current);
    setSaveFailure(null);
    setReloadFailure(null);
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

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      window.clearTimeout(timerRef.current);
      const leaving = leavingSaveRef.current ?? takeLeavingSave();
      leavingSaveRef.current = null;
      if (leaving !== null) {
        void saveEditorDocument(apiRef.current, leaving.design, leaving.document);
      }
    };
  }, []);

  useEffect(() => {
    const leaving = leavingSaveRef.current;
    leavingSaveRef.current = null;
    if (leaving !== null) {
      void saveEditorDocument(apiRef.current, leaving.design, leaving.document);
    }
  }, [loaded.id, loaded.version]);

  function holdLeavingSave() {
    const leaving = takeLeavingSave();
    if (leaving !== null) {
      leavingSaveRef.current = leaving;
    }
  }

  function takeLeavingSave(): LeavingSave | null {
    const state = autosaveRef.current;
    if (state.phase !== "pending" && state.phase !== "failed") {
      return null;
    }
    return {
      design: { ...serverRef.current, version: state.version },
      document: documentRef.current,
    };
  }

  function dispatch(event: AutosaveEvent) {
    const { state, effect } = stepAutosave(autosaveRef.current, event);
    autosaveRef.current = state;
    setAutosave(state);
    // An ignored event leaves a pending save as it is, so its timer must keep running.
    if (effect.type !== "none" || state.phase !== "pending") {
      window.clearTimeout(timerRef.current);
    }
    if (effect.type === "schedule") {
      timerRef.current = window.setTimeout(() => dispatch({ type: "timer" }), effect.delayMs);
    } else if (effect.type === "put") {
      void put(effect.generation, effect.version);
    }
  }

  async function put(generation: number, version: number) {
    const epoch = epochRef.current;
    const result = await saveEditorDocument(apiRef.current, { ...serverRef.current, version }, documentRef.current);
    if (epoch !== epochRef.current || !mountedRef.current) {
      return;
    }
    if (result.kind === "saved") {
      setSaveFailure(null);
      dispatch({ type: "put-ok", version: result.version, generation });
    } else if (result.kind === "stale") {
      dispatch({ type: "put-stale", generation });
    } else {
      setSaveFailure(result);
      dispatch({ type: "put-failed", generation });
    }
  }

  async function reload() {
    const epoch = epochRef.current;
    const result = await apiRef.current.getDesign(serverRef.current.id);
    if (epoch !== epochRef.current || !mountedRef.current) {
      return;
    }
    if (result.kind !== "ok") {
      setReloadFailure(result);
      return;
    }
    epochRef.current += 1;
    serverRef.current = result.value;
    documentRef.current = result.value.document;
    setDocument(result.value.document);
    setSelectedId(null);
    setMenu(null);
    setLengthDraft(null);
    setReloadFailure(null);
    dispatch({ type: "reloaded", version: result.value.version });
  }

  /** flush false waits out the autosave delay. Use it for each keystroke in a text field. */
  function edit(change: DocumentEdit, flush = true) {
    const next = applyDocumentEdit(documentRef.current, change);
    if (next === documentRef.current) {
      return;
    }
    documentRef.current = next;
    setDocument(next);
    dispatch({ type: "local-edit", flush });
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
      edit({ type: "delete-piece", id });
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
      {autosave.phase === "conflict" && (
        <div className="editor-save-banner" role="alert">
          <p>This design was saved in another tab</p>
          <button type="button" onClick={() => void reload()}>
            Reload
          </button>
          {reloadFailure !== null && <p>{saveFailureText(reloadFailure)}</p>}
        </div>
      )}
      <p className="editor-save-status" role="status">
        {isUnsaved(autosave.phase) ? "Unsaved" : ""}
      </p>
      {autosave.phase === "failed" && saveFailure !== null && (
        <p className="editor-save-banner" role="alert">
          {saveFailureText(saveFailure)}
        </p>
      )}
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
          onFlush={() => dispatch({ type: "flush" })}
        />
      </div>
    </main>
  );
}

type LeavingSave = {
  readonly design: Pick<Design, "id" | "name" | "description" | "version">;
  readonly document: Design["document"];
};

function saveFailureText(failure: V1Failure): string {
  const view = mutationView(failure);
  return view.kind === "session" ? "Sign in again to save this design." : view.message;
}

function missingMaterialNotice(name: string | undefined): string {
  const label = name === undefined || name.trim() === "" ? "This piece" : name;
  return `The material for ${label} is not in the materials list. The box is a placeholder.`;
}
