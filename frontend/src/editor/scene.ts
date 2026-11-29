import { Euler, MathUtils, Quaternion } from "three";
import type { DesignDocument } from "../api";
import { vec3 } from "./document";

export type ScenePiece = {
  readonly id: string;
  readonly lengthIn: number;
  readonly positionIn: readonly [number, number, number];
  readonly quaternion: readonly [number, number, number, number]; // x, y, z, w
};

export function scenePieces(document: DesignDocument): readonly ScenePiece[] {
  return document.pieces.map((piece) => {
    const [x, y, z] = vec3(piece.transform.rotationDeg);
    const euler = new Euler(MathUtils.degToRad(x), MathUtils.degToRad(y), MathUtils.degToRad(z), "XYZ");
    const q = new Quaternion().setFromEuler(euler);
    return {
      id: piece.id,
      lengthIn: piece.lengthIn,
      positionIn: vec3(piece.transform.positionIn),
      quaternion: [q.x, q.y, q.z, q.w],
    };
  });
}
