import type { DesignDocument } from "../api";
import { standardLengthsIn } from "../catalog/units";

export type DesignPiece = DesignDocument["pieces"][number];
type DesignConnection = DesignDocument["connections"][number];

export type PositionIn = readonly [number, number, number];

/**
 * move-piece stores the position it is given. The pointer snaps before it sends the edit.
 * set-length stores lengthIn as given. Snap does not apply to length.
 * set-rotation stores rotationDeg as given. The axes are X, Y, Z in degrees.
 * set-material stores the material id. The mesh size is read from that material.
 * delete-piece also removes every connection whose pieceAId or pieceBId is that id.
 * duplicate-piece copies schema fields only, assigns newId, and sets the position to
 * snap(source position + [duplicateShiftIn(stepIn), 0, 0], stepIn). It does not copy connections.
 */
export type DocumentEdit =
  | { readonly type: "add-piece"; readonly piece: DesignPiece }
  | { readonly type: "move-piece"; readonly id: string; readonly positionIn: PositionIn }
  | { readonly type: "set-length"; readonly id: string; readonly lengthIn: number }
  | { readonly type: "set-rotation"; readonly id: string; readonly rotationDeg: PositionIn }
  | { readonly type: "set-material"; readonly id: string; readonly materialId: string }
  | { readonly type: "delete-piece"; readonly id: string }
  | { readonly type: "duplicate-piece"; readonly id: string; readonly newId: string; readonly stepIn: number };

export const defaultSnapStepIn = 0.25;

/** The shortest stock board. Snap does not change it. */
export const defaultPieceLengthIn = standardLengthsIn[0];

/** Returns the same document when the edit names a duplicate or an absent piece id. */
export function applyDocumentEdit(document: DesignDocument, edit: DocumentEdit): DesignDocument {
  switch (edit.type) {
    case "add-piece":
      if (hasPiece(document, edit.piece.id)) {
        return document;
      }
      return { ...document, pieces: [...document.pieces, savedPiece(edit.piece)] };
    case "move-piece":
      if (!hasPiece(document, edit.id)) {
        return document;
      }
      return {
        ...document,
        pieces: document.pieces.map((piece) =>
          piece.id === edit.id
            ? { ...piece, transform: { ...piece.transform, positionIn: [...edit.positionIn] } }
            : piece,
        ),
      };
    case "set-length":
      if (!hasPiece(document, edit.id)) {
        return document;
      }
      return {
        ...document,
        pieces: document.pieces.map((piece) => (piece.id === edit.id ? { ...piece, lengthIn: edit.lengthIn } : piece)),
      };
    case "set-rotation":
      if (!hasPiece(document, edit.id)) {
        return document;
      }
      return {
        ...document,
        pieces: document.pieces.map((piece) =>
          piece.id === edit.id
            ? { ...piece, transform: { ...piece.transform, rotationDeg: [...edit.rotationDeg] } }
            : piece,
        ),
      };
    case "set-material":
      if (!hasPiece(document, edit.id)) {
        return document;
      }
      return {
        ...document,
        pieces: document.pieces.map((piece) =>
          piece.id === edit.id ? { ...piece, materialId: edit.materialId } : piece,
        ),
      };
    case "delete-piece":
      if (!hasPiece(document, edit.id)) {
        return document;
      }
      return {
        ...document,
        pieces: document.pieces.filter((piece) => piece.id !== edit.id),
        connections: document.connections.filter(
          (connection) => connection.pieceAId !== edit.id && connection.pieceBId !== edit.id,
        ),
      };
    case "duplicate-piece": {
      const source = document.pieces.find((piece) => piece.id === edit.id);
      if (source === undefined || hasPiece(document, edit.newId)) {
        return document;
      }
      const [x, y, z] = vec3(source.transform.positionIn);
      const copy = savedPiece(source);
      const positionIn = snapPosition([x + duplicateShiftIn(edit.stepIn), y, z], edit.stepIn);
      return {
        ...document,
        pieces: [
          ...document.pieces,
          { ...copy, id: edit.newId, transform: { ...copy.transform, positionIn: [...positionIn] } },
        ],
      };
    }
    default: {
      const _exhaustive: never = edit;
      return _exhaustive;
    }
  }
}

export function snapPosition(position: PositionIn, stepIn: number): PositionIn {
  const [x, y, z] = position;
  return [snapValue(x, stepIn), snapValue(y, stepIn), snapValue(z, stepIn)];
}

/** At least one step, and about 1 inch when the step is smaller than 1 inch. */
export function duplicateShiftIn(stepIn: number): number {
  return cleanDecimal(Math.max(1, Math.round(1 / stepIn)) * stepIn, stepIn);
}

export function parseSnapStep(raw: string): number | null {
  return positiveInches(raw);
}

/** Length is the exact positive inch value. Snap does not apply. */
export function parseLengthIn(raw: string): number | null {
  return positiveInches(raw);
}

function positiveInches(raw: string): number | null {
  const value = Number(raw);
  return Number.isFinite(value) && value > 0 ? value : null;
}

export function pieceAtOrigin(input: {
  readonly id: string;
  readonly materialId: string;
  readonly name: string;
}): DesignPiece {
  return {
    id: input.id,
    name: input.name,
    materialId: input.materialId,
    roughCut: false,
    lengthIn: defaultPieceLengthIn,
    continuity: { x: true, y: false, z: false },
    transform: { positionIn: [0, 0, 0], rotationDeg: [0, 0, 0] },
  };
}

/** Copies only schema fields, so an extra field such as a quaternion does not reach the API. */
export function documentToSave(document: DesignDocument): DesignDocument {
  return {
    schemaVersion: document.schemaVersion,
    units: document.units,
    pieces: document.pieces.map(savedPiece),
    connections: document.connections.map(savedConnection),
  };
}

/** The API rejects a positionIn or rotationDeg that does not hold exactly 3 numbers. */
export function vec3(values: readonly number[]): [number, number, number] {
  return values.slice(0, 3) as [number, number, number];
}

function hasPiece(document: DesignDocument, id: string): boolean {
  return document.pieces.some((piece) => piece.id === id);
}

function snapValue(value: number, stepIn: number): number {
  return cleanDecimal(Math.round(value / stepIn) * stepIn, stepIn);
}

/** Rounds to the decimal places of the step, so 0.1 and 0.25 steps do not leave binary dust. */
function cleanDecimal(value: number, stepIn: number): number {
  return Number(value.toFixed(decimalPlaces(stepIn)));
}

function decimalPlaces(step: number): number {
  const [mantissa = "", exponent = "0"] = String(step).split("e");
  const fraction = mantissa.split(".")[1] ?? "";
  return Math.min(100, Math.max(0, fraction.length - Number(exponent)));
}

function savedPiece(piece: DesignPiece): DesignPiece {
  return {
    id: piece.id,
    name: piece.name,
    materialId: piece.materialId,
    roughCut: piece.roughCut,
    lengthIn: piece.lengthIn,
    continuity: { x: piece.continuity.x, y: piece.continuity.y, z: piece.continuity.z },
    transform: { positionIn: vec3(piece.transform.positionIn), rotationDeg: vec3(piece.transform.rotationDeg) },
  };
}

function savedConnection(connection: DesignConnection): DesignConnection {
  return {
    id: connection.id,
    pieceAId: connection.pieceAId,
    pieceBId: connection.pieceBId,
    joinType: connection.joinType,
    faceA: connection.faceA,
    faceB: connection.faceB,
    wasteIn: connection.wasteIn,
  };
}
