import { Euler, MathUtils, Quaternion } from "three";
import type { DesignDocument, Material } from "../api";
import { crossSection, type CrossSection } from "../cross-section";
import { vec3, type DesignPiece, type PositionIn } from "./document";

/**
 * Box size in inches on the local axes of a piece mesh.
 * Local X is length. Local Y is thickness. Local Z is width.
 * The center of the box is the position of the piece.
 */
export type BoxIn = readonly [lengthIn: number, thicknessIn: number, widthIn: number];

/**
 * solid is the mesh the canvas fills.
 * A sized piece stores the physical cross-section in solid and the nominal cross-section in nominal.
 * A piece whose material is not in the list stores the placeholder cross-section in solid and has no nominal box.
 */
export type PieceBox =
  | { readonly kind: "sized"; readonly solid: BoxIn; readonly nominal: BoxIn }
  | { readonly kind: "missing-material"; readonly solid: BoxIn; readonly materialId: string };

export type ScenePiece = {
  readonly id: string;
  readonly positionIn: readonly [number, number, number];
  readonly quaternion: readonly [number, number, number, number]; // x, y, z, w
  readonly box: PieceBox;
};

const placeholderSection: CrossSection = { thicknessIn: 1, widthIn: 1 };

/**
 * Does not change the document. Each box keeps the exact lengthIn of its piece.
 * A piece with section uses that finished size. Any other piece uses the material and roughCut.
 * dimensionBasis is not an input.
 */
export function scenePieces(document: DesignDocument, materials: readonly Material[]): readonly ScenePiece[] {
  const materialsById = new Map<string, Material>(materials.map((material) => [material.id, material]));
  return document.pieces.map((piece) => {
    const [x, y, z] = vec3(piece.transform.rotationDeg);
    const euler = new Euler(MathUtils.degToRad(x), MathUtils.degToRad(y), MathUtils.degToRad(z), "XYZ");
    const q = new Quaternion().setFromEuler(euler);
    return {
      id: piece.id,
      positionIn: vec3(piece.transform.positionIn),
      quaternion: [q.x, q.y, q.z, q.w],
      box: pieceBox(piece, materialsById.get(piece.materialId)),
    };
  });
}

function pieceBox(piece: DesignPiece, material: Material | undefined): PieceBox {
  if (piece.section !== undefined) {
    const section = { thicknessIn: piece.section.thicknessIn, widthIn: piece.section.widthIn };
    if (material === undefined) {
      return { kind: "missing-material", solid: box(piece.lengthIn, section), materialId: piece.materialId };
    }
    return { kind: "sized", solid: box(piece.lengthIn, section), nominal: box(piece.lengthIn, section) };
  }
  if (material === undefined) {
    return {
      kind: "missing-material",
      solid: box(piece.lengthIn, placeholderSection),
      materialId: piece.materialId,
    };
  }
  return {
    kind: "sized",
    solid: box(piece.lengthIn, crossSection(material, piece.roughCut)),
    nominal: box(piece.lengthIn, { thicknessIn: material.nominalThicknessIn, widthIn: material.nominalWidthIn }),
  };
}

function box(lengthIn: number, section: CrossSection): BoxIn {
  return [lengthIn, section.thicknessIn, section.widthIn];
}

/** XYZ degrees from a quaternion. Hundredths of a degree, so a 90 degree turn stays 90. */
export function rotationDegFromQuaternion(quaternion: readonly [number, number, number, number]): PositionIn {
  const [x, y, z, w] = quaternion;
  const euler = new Euler().setFromQuaternion(new Quaternion(x, y, z, w), "XYZ");
  return [cleanDegree(euler.x), cleanDegree(euler.y), cleanDegree(euler.z)];
}

function cleanDegree(radians: number): number {
  const degrees = Math.round(MathUtils.radToDeg(radians) * 100) / 100;
  return degrees === 0 ? 0 : degrees;
}
