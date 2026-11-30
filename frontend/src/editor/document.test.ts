import { describe, expect, it } from "vitest";
import type { DesignDocument, Material, MaterialId } from "../api";
import {
  applyDocumentEdit,
  builtPiece,
  defaultPieceLengthIn,
  documentToSave,
  duplicateShiftIn,
  parseLengthIn,
  parseSnapStep,
  pieceAtOrigin,
  snapPosition,
  type DesignPiece,
} from "./document";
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

function material(id: string, sizes: Partial<Material>): Material {
  return {
    id: id as MaterialId,
    name: "2x4",
    species: null,
    grade: null,
    system: true,
    nominalThicknessIn: 2,
    nominalWidthIn: 4,
    actualThicknessIn: 1.5,
    actualWidthIn: 3.5,
    roughThicknessIn: 1.75,
    roughWidthIn: 3.5,
    updatedAt: "2026-01-01T00:00:00Z",
    ...sizes,
  };
}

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
    expect(scenePieces(next, []).map((piece) => piece.positionIn)).toEqual([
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

  it("stores an unsnapped position as given and keeps lengthIn", () => {
    const next = applyDocumentEdit(document, { type: "move-piece", id: rail.id, positionIn: [1.13, 0.07, -2.9] });

    expect(next.pieces[0]!.transform.positionIn).toEqual([1.13, 0.07, -2.9]);
    expect(next.pieces[0]!.lengthIn).toBe(48);
  });

  it("deletes a piece and every connection that names it on either end", () => {
    const post: DesignPiece = { ...rail, id: "00000000-0000-4000-8000-000000000103", name: "post" };
    const base = (id: string, pieceAId: string, pieceBId: string) => ({
      ...document.connections[0]!,
      id,
      pieceAId,
      pieceBId,
    });
    const withPost: DesignDocument = {
      ...document,
      pieces: [rail, stile, post],
      connections: [
        base("a-end", stile.id, post.id),
        base("b-end", rail.id, stile.id),
        base("neither", rail.id, post.id),
      ],
    };

    const next = applyDocumentEdit(withPost, { type: "delete-piece", id: stile.id });

    expect(pieceIds(next)).toEqual([rail.id, post.id]);
    expect(next.connections.map((connection) => connection.id)).toEqual(["neither"]);
  });

  it("returns the same document when it deletes an unknown piece id", () => {
    expect(applyDocumentEdit(document, { type: "delete-piece", id: "missing" })).toBe(document);
  });

  it("stores an exact length and leaves the position unchanged", () => {
    const next = applyDocumentEdit(document, { type: "set-length", id: rail.id, lengthIn: 48.125 });

    expect(next.pieces[0]!.lengthIn).toBe(48.125);
    expect(next.pieces[0]!.transform).toEqual(rail.transform);
    expect(rail.lengthIn).toBe(48);
  });

  it("returns the same document when it sets the length of an unknown piece id", () => {
    expect(applyDocumentEdit(document, { type: "set-length", id: "missing", lengthIn: 12 })).toBe(document);
  });

  it("stores a rotation and leaves the length unchanged", () => {
    const next = applyDocumentEdit(document, { type: "set-rotation", id: rail.id, rotationDeg: [0, 45.5, 0] });

    expect(next.pieces[0]!.transform.rotationDeg).toEqual([0, 45.5, 0]);
    expect(next.pieces[0]!.lengthIn).toBe(48);
  });

  it("stores a new material id and leaves the length unchanged", () => {
    const next = applyDocumentEdit(document, {
      type: "set-material",
      id: rail.id,
      materialId: "00000000-0000-4000-8000-000000000299",
    });

    expect(next.pieces[0]!.materialId).toBe("00000000-0000-4000-8000-000000000299");
    expect(next.pieces[0]!.lengthIn).toBe(48);
  });

  it("stores a new name and leaves the other piece and the length", () => {
    const next = applyDocumentEdit(document, { type: "set-name", id: rail.id, name: " top rail " });

    expect(next.pieces[0]!.name).toBe(" top rail ");
    expect(next.pieces[0]!.lengthIn).toBe(48);
    expect(next.pieces[1]).toBe(stile);
  });

  it("returns the same document when it names an unknown piece id", () => {
    expect(applyDocumentEdit(document, { type: "set-name", id: "missing", name: "x" })).toBe(document);
  });

  it("stores rough cut and the scene solid uses rough or dressed inches", () => {
    const twoByFour = material(rail.materialId, {});
    const exact = applyDocumentEdit(document, { type: "set-length", id: rail.id, lengthIn: 48.125 });

    const rough = applyDocumentEdit(exact, { type: "set-rough-cut", id: rail.id, roughCut: true });
    const dressed = applyDocumentEdit(rough, { type: "set-rough-cut", id: rail.id, roughCut: false });

    expect(rough.pieces[0]!.roughCut).toBe(true);
    expect(dressed.pieces[0]!.roughCut).toBe(false);
    expect(scenePieces(rough, [twoByFour])[0]!.box.solid).toEqual([48.125, 1.75, 3.5]);
    expect(scenePieces(dressed, [twoByFour])[0]!.box.solid).toEqual([48.125, 1.5, 3.5]);
  });

  it("stores a finished section and the scene solid uses that size", () => {
    const twoByFour = material(rail.materialId, {});
    const next = applyDocumentEdit(document, {
      type: "set-section",
      id: rail.id,
      thicknessIn: 3,
      widthIn: 3.5,
    });

    expect(next.pieces[0]!.section).toEqual({ thicknessIn: 3, widthIn: 3.5 });
    expect(scenePieces(next, [twoByFour])[0]!.box.solid).toEqual([48, 3, 3.5]);
    expect(documentToSave(next).pieces[0]!.section).toEqual({ thicknessIn: 3, widthIn: 3.5 });
    expect(documentToSave(document).pieces[0]).not.toHaveProperty("section");
  });

  it("changes the scene solid with the material and keeps the exact length", () => {
    const twoByFour = material(rail.materialId, {});
    const twoBySix = material("00000000-0000-4000-8000-000000000202", {
      nominalWidthIn: 6,
      actualWidthIn: 5.5,
      roughWidthIn: 5.5,
    });
    const exact = applyDocumentEdit(document, { type: "set-length", id: rail.id, lengthIn: 48.125 });

    const next = applyDocumentEdit(exact, { type: "set-material", id: rail.id, materialId: twoBySix.id });

    expect(next.pieces[0]!.lengthIn).toBe(48.125);
    expect(scenePieces(next, [twoByFour, twoBySix])[0]!.box.solid).toEqual([48.125, 1.5, 5.5]);
  });

  it("stores one continuity axis and keeps the other two", () => {
    const next = applyDocumentEdit(document, {
      type: "set-continuity",
      id: stile.id,
      continuity: { ...stile.continuity, z: true },
    });

    expect(next.pieces[1]!.continuity).toEqual({ x: false, y: true, z: true });
    expect(stile.continuity).toEqual({ x: false, y: true, z: false });
  });

  it("returns the same document when it sets the continuity of an unknown piece id", () => {
    expect(
      applyDocumentEdit(document, { type: "set-continuity", id: "missing", continuity: { x: true, y: true, z: true } }),
    ).toBe(document);
  });

  it("duplicates a piece with a new id, the same length, and a shifted position", () => {
    const newId = "00000000-0000-4000-8000-000000000104";
    const source = structuredClone(stile);

    const next = applyDocumentEdit(document, { type: "duplicate-piece", id: stile.id, newId, stepIn: 0.25 });

    expect(pieceIds(next)).toEqual([rail.id, stile.id, newId]);
    expect(next.pieces[2]).toStrictEqual({
      ...stile,
      id: newId,
      transform: { positionIn: [1 + duplicateShiftIn(0.25), 2, 3], rotationDeg: [0, 90, 0] },
    });
    expect(next.connections).toBe(document.connections);
    expect(stile).toStrictEqual(source);
  });

  it.each([
    ["an unknown id", "missing", "00000000-0000-4000-8000-000000000104"],
    ["an existing newId", stile.id, rail.id],
  ])("returns the same document when it duplicates with %s", (_name, id, newId) => {
    expect(applyDocumentEdit(document, { type: "duplicate-piece", id, newId, stepIn: 0.25 })).toBe(document);
  });
});

describe("snapPosition", () => {
  it("rounds each axis to the nearest step", () => {
    expect(snapPosition([1.1, 0.2, -0.4], 0.25)).toStrictEqual([1, 0.25, -0.5]);
  });

  it("keeps a position that is already on the grid", () => {
    expect(snapPosition([1.75, -3, 0.5], 0.25)).toStrictEqual([1.75, -3, 0.5]);
  });

  it("leaves no binary dust for a 0.1 step", () => {
    expect(snapPosition([0.29, 0.71, -0.33], 0.1)).toStrictEqual([0.3, 0.7, -0.3]);
  });
});

describe("duplicateShiftIn", () => {
  it.each([
    [0.25, 1],
    [0.1, 1],
    [2, 2],
  ])("step %d shifts by %d", (step, shift) => {
    expect(duplicateShiftIn(step)).toBe(shift);
  });
});

describe("parseLengthIn", () => {
  it("keeps an exact positive length", () => {
    expect(parseLengthIn("48.125")).toBe(48.125);
  });

  it.each(["", "0", "-4", "abc"])("rejects %j", (raw) => {
    expect(parseLengthIn(raw)).toBeNull();
  });
});

describe("parseSnapStep", () => {
  it("accepts a positive number", () => {
    expect(parseSnapStep("0.25")).toBe(0.25);
  });

  it.each(["", "0", "abc"])("rejects %j", (raw) => {
    expect(parseSnapStep(raw)).toBeNull();
  });
});

describe("pieceAtOrigin", () => {
  it("uses the shortest stock length and the origin", () => {
    const piece = pieceAtOrigin({ id: "new", materialId: rail.materialId, name: "2x4" });

    expect(piece.lengthIn).toBe(defaultPieceLengthIn);
    expect(piece.lengthIn).toBe(96);
    expect(piece.transform.positionIn).toEqual([0, 0, 0]);
  });

  it("is continuous on the length axis only", () => {
    const piece = pieceAtOrigin({ id: "new", materialId: rail.materialId, name: "2x4" });

    expect(piece.continuity).toEqual({ x: true, y: false, z: false });
  });
});

describe("builtPiece", () => {
  it("stores the finished size and can split on every side", () => {
    const lumber = material(rail.materialId, {});
    const piece = builtPiece({ id: "built", material: lumber, thicknessIn: 3, widthIn: 3.5, lengthIn: 48.125 });

    expect(piece.name).toBe("2x4 built");
    expect(piece.section).toEqual({ thicknessIn: 3, widthIn: 3.5 });
    expect(piece.continuity).toEqual({ x: false, y: false, z: false });
    expect(piece.lengthIn).toBe(48.125);
  });
});
