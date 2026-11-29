import { describe, expect, it, vi } from "vitest";
import type { Design, DesignId, Material, MaterialId } from "../api";
import { stubClient } from "../test-client";
import { loadEditor } from "./model";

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
