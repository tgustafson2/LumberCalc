import { useEffect, useRef, useState } from "react";
import type { Material } from "../api";
import { defaultPieceLengthIn, parseLengthIn, type DesignPiece, type DocumentEdit } from "./document";

export function PieceInspector(props: {
  readonly piece: DesignPiece | undefined;
  readonly materials: readonly Material[];
  readonly materialsFailed: boolean;
  readonly onEdit: (edit: DocumentEdit, flush?: boolean) => void;
  readonly onFlush: () => void;
}) {
  const { piece, onEdit } = props;
  if (piece === undefined) {
    return (
      <aside className="editor-inspector">
        <p>Select a piece.</p>
      </aside>
    );
  }
  return (
    <aside className="editor-inspector">
      <label>
        Name
        <input
          value={piece.name}
          onChange={(event) => onEdit({ type: "set-name", id: piece.id, name: event.target.value }, false)}
          onBlur={props.onFlush}
        />
      </label>
      <label>
        Material
        <PieceMaterialSelect
          materialId={piece.materialId}
          materials={props.materials}
          materialsFailed={props.materialsFailed}
          onChange={(materialId) => onEdit({ type: "set-material", id: piece.id, materialId })}
        />
      </label>
      {piece.section === undefined ? null : <p>Made from this lumber.</p>}
      <label>
        <input
          type="checkbox"
          checked={piece.roughCut}
          onChange={(event) => onEdit({ type: "set-rough-cut", id: piece.id, roughCut: event.target.checked })}
        />{" "}
        Rough cut
      </label>
      {piece.section === undefined ? (
        <LumberLength piece={piece} onEdit={onEdit} />
      ) : (
        <BuiltSize key={piece.id} piece={piece} section={piece.section} onEdit={onEdit} />
      )}
    </aside>
  );
}

function LumberLength(props: { readonly piece: DesignPiece; readonly onEdit: (edit: DocumentEdit) => void }) {
  const { piece, onEdit } = props;
  return (
    <>
      <label>
        <input
          type="checkbox"
          checked={piece.continuity.x}
          onChange={(event) =>
            onEdit({
              type: "set-continuity",
              id: piece.id,
              continuity: { x: event.target.checked, y: piece.continuity.y, z: piece.continuity.z },
            })
          }
        />{" "}
        Cut this length from one board
      </label>
      {piece.continuity.x ? null : <p>This length can come from more than one board.</p>}
    </>
  );
}

function BuiltSize(props: {
  readonly piece: DesignPiece;
  readonly section: { readonly thicknessIn: number; readonly widthIn: number };
  readonly onEdit: (edit: DocumentEdit) => void;
}) {
  const { piece, section, onEdit } = props;
  const [thickness, setThickness] = useState<string | null>(null);
  const [width, setWidth] = useState<string | null>(null);

  function commit(nextThickness: string, nextWidth: string) {
    const thicknessIn = parseLengthIn(nextThickness);
    const widthIn = parseLengthIn(nextWidth);
    setThickness(null);
    setWidth(null);
    if (thicknessIn === null || widthIn === null) {
      return;
    }
    if (thicknessIn === section.thicknessIn && widthIn === section.widthIn) {
      return;
    }
    onEdit({ type: "set-section", id: piece.id, thicknessIn, widthIn });
  }

  function setSplit(axis: "x" | "y" | "z", canSplit: boolean) {
    onEdit({
      type: "set-continuity",
      id: piece.id,
      continuity: { ...piece.continuity, [axis]: !canSplit },
    });
  }

  return (
    <>
      <label>
        Thickness (in)
        <input
          name="thickness"
          inputMode="decimal"
          aria-label="Thickness (in)"
          value={thickness ?? String(section.thicknessIn)}
          onChange={(event) => setThickness(event.target.value)}
          onBlur={(event) => commit(event.target.value, width ?? String(section.widthIn))}
        />
      </label>
      <label>
        Width (in)
        <input
          name="width"
          inputMode="decimal"
          aria-label="Width (in)"
          value={width ?? String(section.widthIn)}
          onChange={(event) => setWidth(event.target.value)}
          onBlur={(event) => commit(thickness ?? String(section.thicknessIn), event.target.value)}
        />
      </label>
      <fieldset>
        <legend>Can split</legend>
        <p>Check a way to make that side from more than one board.</p>
        <label>
          <input
            type="checkbox"
            checked={!piece.continuity.x}
            onChange={(event) => setSplit("x", event.target.checked)}
          />{" "}
          Along the length
        </label>
        <label>
          <input
            type="checkbox"
            checked={!piece.continuity.y}
            onChange={(event) => setSplit("y", event.target.checked)}
          />{" "}
          Through the thickness
        </label>
        <label>
          <input
            type="checkbox"
            checked={!piece.continuity.z}
            onChange={(event) => setSplit("z", event.target.checked)}
          />{" "}
          Across the width
        </label>
      </fieldset>
    </>
  );
}

/** Asks for the finished size, then the caller adds the piece. */
export function BuiltPieceDialog(props: {
  readonly material: Material;
  readonly onAdd: (size: { readonly thicknessIn: number; readonly widthIn: number; readonly lengthIn: number }) => void;
  readonly onCancel: () => void;
}) {
  const { material, onAdd, onCancel } = props;
  const dialog = useRef<HTMLDialogElement>(null);
  const settled = useRef(false);
  const onCancelRef = useRef(onCancel);
  onCancelRef.current = onCancel;
  const [thickness, setThickness] = useState(String(material.actualThicknessIn * 2));
  const [width, setWidth] = useState(String(material.actualWidthIn));
  const [length, setLength] = useState(String(defaultPieceLengthIn));
  const thicknessIn = parseLengthIn(thickness);
  const widthIn = parseLengthIn(width);
  const lengthIn = parseLengthIn(length);
  const ready = thicknessIn !== null && widthIn !== null && lengthIn !== null;

  useEffect(() => {
    const node = dialog.current;
    if (node === null) {
      return;
    }
    node.showModal();
    function onEscape(event: Event) {
      event.preventDefault();
      if (settled.current) {
        return;
      }
      settled.current = true;
      onCancelRef.current();
    }
    node.addEventListener("cancel", onEscape);
    return () => {
      node.removeEventListener("cancel", onEscape);
      if (node.open) {
        node.close();
      }
    };
  }, []);

  function add() {
    if (thicknessIn === null || widthIn === null || lengthIn === null || settled.current) {
      return;
    }
    settled.current = true;
    onAdd({ thicknessIn, widthIn, lengthIn });
  }

  return (
    <dialog ref={dialog} className="editor-dialog" aria-labelledby="built-piece-title">
      <form
        method="dialog"
        onSubmit={(event) => {
          event.preventDefault();
          add();
        }}
      >
        <h2 id="built-piece-title">Built piece</h2>
        <p>Enter the finished size. This piece is made from {material.name}.</p>
        <label>
          Thickness (in)
          <input
            name="thickness"
            inputMode="decimal"
            aria-label="Thickness (in)"
            value={thickness}
            autoFocus
            onChange={(event) => setThickness(event.target.value)}
          />
        </label>
        <label>
          Width (in)
          <input
            name="width"
            inputMode="decimal"
            aria-label="Width (in)"
            value={width}
            onChange={(event) => setWidth(event.target.value)}
          />
        </label>
        <label>
          Length (in)
          <input
            name="length"
            inputMode="decimal"
            aria-label="Length (in)"
            value={length}
            onChange={(event) => setLength(event.target.value)}
          />
        </label>
        <div className="editor-dialog-actions">
          <button
            type="button"
            onClick={() => {
              if (settled.current) {
                return;
              }
              settled.current = true;
              onCancel();
            }}
          >
            Cancel
          </button>
          <button type="submit" disabled={!ready}>
            Add
          </button>
        </div>
      </form>
    </dialog>
  );
}

/** Keeps a "Missing material" option for a material id that is not in the list. */
export function PieceMaterialSelect(props: {
  readonly materialId: string;
  readonly materials: readonly Material[];
  readonly materialsFailed: boolean;
  readonly onChange: (materialId: string) => void;
}) {
  const { materialId, materials } = props;
  return (
    <select
      value={materialId}
      disabled={props.materialsFailed || materials.length === 0}
      onChange={(event) => props.onChange(event.target.value)}
    >
      {materials.every((item) => item.id !== materialId) && <option value={materialId}>Missing material</option>}
      {materials.map((item) => (
        <option key={item.id} value={item.id}>
          {item.name}
        </option>
      ))}
    </select>
  );
}
