import { describe, expect, it } from "vitest";
import type { DesignDocument, Material, MaterialId } from "../api";
import { rotationDegFromQuaternion, scenePieces } from "./scene";

const half = Math.SQRT1_2;

const twoByFour: Material = {
  id: "00000000-0000-4000-8000-000000000201" as MaterialId,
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
};

type Piece = DesignDocument["pieces"][number];

function pieceWith(fields: Partial<Piece>): Piece {
  return {
    id: "00000000-0000-4000-8000-000000000101",
    name: "rail",
    materialId: twoByFour.id,
    roughCut: false,
    lengthIn: 48.125,
    continuity: { x: true, y: false, z: false },
    transform: { positionIn: [1, 2, 3], rotationDeg: [0, 0, 0] },
    ...fields,
  };
}

function documentWith(...pieces: Piece[]): DesignDocument {
  return { schemaVersion: 1, units: "in", pieces, connections: [] };
}

describe("scenePieces", () => {
  it("reads id and position, and does not change the document", () => {
    const document = documentWith(pieceWith({}));
    const before = JSON.stringify(document);

    const [piece] = scenePieces(document, [twoByFour]);

    expect(piece).toMatchObject({ id: "00000000-0000-4000-8000-000000000101", positionIn: [1, 2, 3] });
    expect(JSON.stringify(document)).toBe(before);
  });

  it.each<[number[], number[]]>([
    [[0, 0, 0], [0, 0, 0, 1]],
    [[90, 0, 0], [half, 0, 0, half]],
    [[0, 90, 0], [0, half, 0, half]],
    [[0, 0, 90], [0, 0, half, half]],
  ])("turns rotationDeg %j into quaternion %j", (rotationDeg, expected) => {
    const document = documentWith(pieceWith({ transform: { positionIn: [1, 2, 3], rotationDeg } }));

    const [piece] = scenePieces(document, [twoByFour]);

    expect(piece!.quaternion).toHaveLength(4);
    piece!.quaternion.forEach((value, axis) => expect(value).toBeCloseTo(expected[axis]!, 10));
  });

  it("gives a dressed 2x4 a 1.5 by 3.5 solid with the exact length", () => {
    const [piece] = scenePieces(documentWith(pieceWith({ roughCut: false })), [twoByFour]);

    expect(piece!.box).toEqual({ kind: "sized", solid: [48.125, 1.5, 3.5], nominal: [48.125, 2, 4] });
  });

  it("uses the finished section instead of the material size", () => {
    const [piece] = scenePieces(
      documentWith(pieceWith({ section: { thicknessIn: 3, widthIn: 7 }, roughCut: true })),
      [twoByFour],
    );

    expect(piece!.box).toEqual({ kind: "sized", solid: [48.125, 3, 7], nominal: [48.125, 3, 7] });
  });

  it("gives a rough-cut 2x4 a 1.75 by 3.5 solid and the same nominal box", () => {
    const [piece] = scenePieces(documentWith(pieceWith({ roughCut: true })), [twoByFour]);

    expect(piece!.box).toEqual({ kind: "sized", solid: [48.125, 1.75, 3.5], nominal: [48.125, 2, 4] });
  });

  it("gives a placeholder to a piece whose material is not in the list, and sizes the other pieces", () => {
    const orphanId = "00000000-0000-4000-8000-000000000299";
    const orphan = pieceWith({
      id: "00000000-0000-4000-8000-000000000102",
      materialId: orphanId,
    });

    const [sized, placeholder] = scenePieces(documentWith(pieceWith({}), orphan), [twoByFour]);

    expect(sized!.box.kind).toBe("sized");
    expect(placeholder!.box).toEqual({ kind: "missing-material", solid: [48.125, 1, 1], materialId: orphanId });
  });
});

describe("rotationDegFromQuaternion", () => {
  it("reads an identity quaternion as zero degrees", () => {
    expect(rotationDegFromQuaternion([0, 0, 0, 1])).toEqual([0, 0, 0]);
  });

  it("reads a quarter turn about Y as 90 degrees", () => {
    expect(rotationDegFromQuaternion([0, half, 0, half])).toEqual([0, 90, 0]);
  });
});
