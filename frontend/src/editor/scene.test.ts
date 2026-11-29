import { describe, expect, it } from "vitest";
import type { DesignDocument } from "../api";
import { scenePieces } from "./scene";

const half = Math.SQRT1_2;

function documentWith(rotationDeg: number[]): DesignDocument {
  return {
    schemaVersion: 1,
    units: "in",
    pieces: [
      {
        id: "00000000-0000-4000-8000-000000000101",
        name: "rail",
        materialId: "00000000-0000-4000-8000-000000000201",
        roughCut: false,
        lengthIn: 48,
        continuity: { x: true, y: false, z: false },
        transform: { positionIn: [1, 2, 3], rotationDeg },
      },
    ],
    connections: [],
  };
}

describe("scenePieces", () => {
  it("reads id, length, and position, and does not change the document", () => {
    const document = documentWith([0, 90, 0]);
    const before = JSON.stringify(document);

    const [piece] = scenePieces(document);

    expect(piece).toMatchObject({ id: "00000000-0000-4000-8000-000000000101", lengthIn: 48, positionIn: [1, 2, 3] });
    expect(JSON.stringify(document)).toBe(before);
  });

  it.each<[number[], number[]]>([
    [[0, 0, 0], [0, 0, 0, 1]],
    [[90, 0, 0], [half, 0, 0, half]],
    [[0, 90, 0], [0, half, 0, half]],
    [[0, 0, 90], [0, 0, half, half]],
  ])("turns rotationDeg %j into quaternion %j", (rotationDeg, expected) => {
    const [piece] = scenePieces(documentWith(rotationDeg));

    expect(piece!.quaternion).toHaveLength(4);
    piece!.quaternion.forEach((value, axis) => expect(value).toBeCloseTo(expected[axis]!, 10));
  });
});
