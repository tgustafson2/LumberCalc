import { describe, expect, it } from "vitest";
import type { Material, MaterialId } from "../api";
import {
  draftFromSettings,
  optimizeNames,
  requestFromDraft,
  viewFromRun,
  type OptimizeDraft,
  type SucceededRun,
} from "./optimize";

const pine = "00000000-0000-4000-8000-000000000010" as MaterialId;
const gone = "00000000-0000-4000-8000-000000000011" as MaterialId;

const material: Material = {
  id: pine,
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

const names = optimizeNames([material], [{ id: "piece-1", name: "rail" }]);

describe("draftFromSettings", () => {
  it("keeps the stored kerf text when use kerf is off", () => {
    expect(draftFromSettings({ useKerf: false, kerfInches: 0.0625, dimensionBasis: "actual" })).toEqual({
      useKerf: false,
      kerfText: "0.0625",
      dimensionBasis: "actual",
    });
  });
});

describe("requestFromDraft", () => {
  it("ignores the kerf text when use kerf is off", () => {
    expect(requestFromDraft({ useKerf: false, kerfText: "nope", dimensionBasis: "nominal" })).toEqual({
      kind: "ok",
      request: { useKerf: false, dimensionBasis: "nominal" },
    });
  });

  it("parses the kerf text when use kerf is on", () => {
    expect(requestFromDraft({ useKerf: true, kerfText: "1/8", dimensionBasis: "actual" })).toEqual({
      kind: "ok",
      request: { useKerf: true, kerfInches: 0.125, dimensionBasis: "actual" },
    });
  });

  it.each(["", "0", "abc", "-1"])("returns the parseInches problem for %j", (kerfText) => {
    const draft: OptimizeDraft = { useKerf: true, kerfText, dimensionBasis: "nominal" };
    expect(requestFromDraft(draft)).toEqual({ kind: "invalid", problem: "Enter inches greater than 0." });
  });
});

describe("viewFromRun", () => {
  const run: SucceededRun = {
    totalCostCents: 1596,
    purchases: [{ materialId: pine, lengthIn: 96, count: 2, unitCents: 798, lineCents: 1596 }],
    groups: [
      {
        section: "1.5x3.5",
        wasteIn: 30,
        boards: [
          {
            materialId: pine,
            lengthIn: 96,
            count: 1,
            leftoverIn: 18,
            kept: true,
            cuts: [
              { pieceId: "piece-1", index: 0, of: 2, spanIn: 78 },
              { pieceId: "piece-9", index: 0, of: 1, spanIn: 0.5 },
            ],
          },
          { materialId: gone, lengthIn: 120, count: 1, leftoverIn: 12, kept: false, cuts: [] },
        ],
      },
    ],
  };

  it("labels the buy list and the cuts", () => {
    expect(viewFromRun({ kind: "ok", run }, names)).toEqual({
      kind: "succeeded",
      totalLabel: "$15.96",
      purchases: [
        { label: "2x4 SPF", lengthLabel: "8 ft", count: 2, unitLabel: "$7.98", lineLabel: "$15.96" },
      ],
      groups: [
        {
          section: "1.5x3.5",
          wasteLabel: "2 ft 6 in",
          boards: [
            {
              label: "2x4 SPF",
              lengthLabel: "8 ft",
              count: 1,
              leftoverLabel: "1 ft 6 in",
              kept: true,
              cuts: [
                { label: "rail", place: "1 of 2", spanLabel: "6 ft 6 in" },
                { label: "piece-9", place: "1 of 1", spanLabel: "0.5 in" },
              ],
            },
            {
              label: "Unavailable material",
              lengthLabel: "10 ft",
              count: 1,
              leftoverLabel: "1 ft",
              kept: false,
              cuts: [],
            },
          ],
        },
      ],
    });
  });

  it("labels each missing price", () => {
    expect(
      viewFromRun(
        {
          kind: "missing-prices",
          gaps: [
            { materialId: pine, lengthIn: 144 },
            { materialId: gone, lengthIn: 96 },
          ],
        },
        names,
      ),
    ).toEqual({
      kind: "missing-prices",
      gaps: [
        { label: "2x4 SPF", lengthLabel: "12 ft" },
        { label: "Unavailable material", lengthLabel: "8 ft" },
      ],
    });
  });

  it.each(["empty-design", "infeasible"] as const)("keeps %s", (kind) => {
    expect(viewFromRun({ kind }, names)).toEqual({ kind });
  });
});
