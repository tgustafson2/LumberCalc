import { describe, expect, it } from "vitest";
import type { DesignDocument } from "../api";
import { applyDocumentEdit, documentToSave, type DesignPiece } from "./document";
import { scenePieces } from "./scene";

const rail: DesignPiece = {
  id: "00000000-0000-4000-8000-000000000101",
  name: "rail",
  materialId: "00000000-0000-4000-8000-000000000201",
  roughCut: false,
  lengthIn: 48,
  continuity: { x: true, y: false, z: false },
  transform: { positionIn: [0, 0, 0], rotationDeg: [0, 0, 0] },
};

const stile: DesignPiece = {
  id: "00000000-0000-4000-8000-000000000102",
  name: "stile",
  materialId: "00000000-0000-4000-8000-000000000201",
  roughCut: true,
  lengthIn: 36,
  continuity: { x: false, y: true, z: false },
  transform: { positionIn: [1, 2, 3], rotationDeg: [0, 90, 0] },
};

const document: DesignDocument = {
  schemaVersion: 1,
  units: "in",
  pieces: [rail, stile],
  connections: [
    {
      id: "conn-1",
      pieceAId: rail.id,
      pieceBId: stile.id,
      joinType: "butt",
      faceA: "end",
      faceB: "face",
      wasteIn: 0,
    },
  ],
};

const pieceIds = (doc: DesignDocument) => doc.pieces.map((piece) => piece.id);

describe("documentToSave", () => {
  it("keeps piece ids in order and deep-equals a loaded document with no edits", () => {
    const loaded: DesignDocument = JSON.parse(JSON.stringify(document));

    const saved = documentToSave(loaded);

    expect(pieceIds(saved)).toEqual([rail.id, stile.id]);
    expect(saved).toStrictEqual(document);
  });

  it("drops a quaternion field on a piece and keeps the piece ids", () => {
    const withQuaternion = {
      ...document,
      pieces: [{ ...rail, quaternion: [0, 0, 0, 1] }, stile],
    };

    const saved = documentToSave(withQuaternion);

    expect(pieceIds(saved)).toEqual([rail.id, stile.id]);
    expect("quaternion" in saved.pieces[0]!).toBe(false);
    expect(saved).toStrictEqual(document);
  });
});

describe("applyDocumentEdit", () => {
  it("moves a piece in the next document and in the scene, and keeps every piece id", () => {
    const next = applyDocumentEdit(document, { type: "move-piece", id: stile.id, positionIn: [10, 20, 30] });

    expect(pieceIds(next)).toEqual([rail.id, stile.id]);
    expect(next.pieces[1]!.transform).toEqual({ positionIn: [10, 20, 30], rotationDeg: [0, 90, 0] });
    expect(scenePieces(next).map((piece) => piece.positionIn)).toEqual([
      [0, 0, 0],
      [10, 20, 30],
    ]);
    expect(next.pieces[0]).toBe(rail);
    expect(next.connections).toBe(document.connections);
    expect(stile.transform.positionIn).toEqual([1, 2, 3]);
  });

  it("returns the same document when it moves an unknown piece id", () => {
    const next = applyDocumentEdit(document, { type: "move-piece", id: "missing", positionIn: [5, 5, 5] });

    expect(next).toBe(document);
  });

  it("appends a piece and keeps the existing ids", () => {
    const post: DesignPiece = { ...rail, id: "00000000-0000-4000-8000-000000000103", name: "post" };

    const next = applyDocumentEdit(document, { type: "add-piece", piece: post });

    expect(pieceIds(next)).toEqual([rail.id, stile.id, post.id]);
    expect(next.pieces[2]).toEqual(post);
    expect(document.pieces).toEqual([rail, stile]);
  });

  it("returns the same document when it adds a duplicate piece id", () => {
    const next = applyDocumentEdit(document, { type: "add-piece", piece: { ...stile, name: "copy" } });

    expect(next).toBe(document);
  });
});
