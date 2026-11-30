import { describe, expect, it, vi } from "vitest";
import type { Design, DesignDocument, DesignId, Material, MaterialId } from "../api";
import { stubClient } from "../test-client";
import type { DesignPiece } from "./document";
import { loadEditor, saveEditorDocument } from "./model";

const designId = "00000000-0000-4000-8000-000000000001" as DesignId;

const design: Design = {
  id: designId,
  name: "Shelf",
  description: "A wall shelf",
  version: 4,
  updatedAt: "2026-03-15T18:04:00.000Z",
  document: { schemaVersion: 1, units: "in", pieces: [], connections: [] },
  publication: { kind: "unpublished" },
};

const material: Material = {
  id: "00000000-0000-4000-8000-000000000010" as MaterialId,
  name: "2x4 SPF",
  species: null,
  grade: null,
  system: true,
  nominalThicknessIn: 2,
  nominalWidthIn: 4,
  actualThicknessIn: 1.5,
  actualWidthIn: 3.5,
  roughThicknessIn: 1.75,
  roughWidthIn: 3.75,
  updatedAt: "2026-03-15T18:04:00.000Z",
};

const okDesign = async () => ({ kind: "ok" as const, value: design });
const signal = () => new AbortController().signal;

describe("loadEditor", () => {
  it("returns absent for a blank param", async () => {
    const getDesign = vi.fn();

    await expect(loadEditor(stubClient({ getDesign }), "   ", signal())).resolves.toEqual({ kind: "absent" });
  });

  it("returns absent when getDesign responds 404", async () => {
    const getDesign = async () => ({ kind: "failed" as const, status: 404, message: "not found" });

    await expect(loadEditor(stubClient({ getDesign }), designId, signal())).resolves.toEqual({ kind: "absent" });
  });

  it("returns the design and the materials", async () => {
    const listMaterials = async () => ({ kind: "ok" as const, value: [material] });

    await expect(
      loadEditor(stubClient({ getDesign: okDesign, listMaterials }), designId, signal()),
    ).resolves.toEqual({ kind: "ready", design, materials: [material], materialsFailure: null });
  });

  it("returns the design with no materials and the failure when materials fail", async () => {
    const listMaterials = async () => ({ kind: "failed" as const, status: 500, message: "materials failed" });

    await expect(
      loadEditor(stubClient({ getDesign: okDesign, listMaterials }), designId, signal()),
    ).resolves.toEqual({
      kind: "ready",
      design,
      materials: [],
      materialsFailure: { kind: "failed", status: 500, message: "materials failed" },
    });
  });
});

describe("saveEditorDocument", () => {
  const rail: DesignPiece = {
    id: "00000000-0000-4000-8000-000000000101",
    name: "rail",
    materialId: material.id,
    roughCut: false,
    lengthIn: 48,
    continuity: { x: true, y: false, z: false },
    transform: { positionIn: [1, 2, 3], rotationDeg: [0, 90, 0] },
  };
  const saved: DesignDocument = { ...design.document, pieces: [rail] };
  const edited = { ...saved, pieces: [{ ...rail, quaternion: [0, 0, 0, 1] }] };

  it("sends the loaded name, description, and version with the saved document", async () => {
    const replaceDesign = vi.fn(async () => ({ kind: "ok" as const, value: { ...design, version: 5 } }));

    const result = await saveEditorDocument(stubClient({ replaceDesign }), design, edited);

    expect(replaceDesign).toHaveBeenCalledWith(
      designId,
      { name: "Shelf", description: "A wall shelf", document: saved, version: 4 },
      { signal: undefined },
    );
    expect(result).toEqual({ kind: "saved", version: 5 });
  });

  it("returns stale for a 409 stale version", async () => {
    const replaceDesign = async () => ({ kind: "failed" as const, status: 409, message: "stale version" });

    await expect(saveEditorDocument(stubClient({ replaceDesign }), design, edited)).resolves.toEqual({
      kind: "stale",
    });
  });

  it("returns any other failure unchanged", async () => {
    const conflict = { kind: "failed" as const, status: 409, message: "name taken" };

    await expect(
      saveEditorDocument(stubClient({ replaceDesign: async () => conflict }), design, edited),
    ).resolves.toEqual(conflict);
    await expect(
      saveEditorDocument(stubClient({ replaceDesign: async () => ({ kind: "unauthorized" }) }), design, edited),
    ).resolves.toEqual({ kind: "unauthorized" });
  });
});
