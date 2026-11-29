import type { DesignDocument } from "../api";

export type DesignPiece = DesignDocument["pieces"][number];
type DesignConnection = DesignDocument["connections"][number];

export type PositionIn = readonly [number, number, number];

export type DocumentEdit =
  | { readonly type: "add-piece"; readonly piece: DesignPiece }
  | { readonly type: "move-piece"; readonly id: string; readonly positionIn: PositionIn };

/** Returns the same document when the edit names a duplicate or an absent piece id. */
export function applyDocumentEdit(document: DesignDocument, edit: DocumentEdit): DesignDocument {
  switch (edit.type) {
    case "add-piece":
      if (document.pieces.some((piece) => piece.id === edit.piece.id)) {
        return document;
      }
      return { ...document, pieces: [...document.pieces, savedPiece(edit.piece)] };
    case "move-piece":
      if (!document.pieces.some((piece) => piece.id === edit.id)) {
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
  }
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
