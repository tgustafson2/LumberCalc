import type { Material, MaterialId, V1Failure } from "../api";
import { materialLabel, unavailableMaterialLabel } from "../catalog/model";
import { formatCents, formatInches, formatLength, parseInches } from "../catalog/units";

export type DimensionBasis = "nominal" | "actual";

export const dimensionBases = [
  { value: "nominal", label: "Nominal" },
  { value: "actual", label: "Actual" },
] as const satisfies readonly { readonly value: DimensionBasis; readonly label: string }[];

export type UserSettings = {
  readonly useKerf: boolean;
  /** The stored width, even when useKerf is false. */
  readonly kerfInches: number;
  readonly dimensionBasis: DimensionBasis;
};

export type OptimizeDraft = {
  readonly useKerf: boolean;
  readonly kerfText: string;
  readonly dimensionBasis: DimensionBasis;
};

export type OptimizeRequest =
  | { readonly useKerf: false; readonly dimensionBasis: DimensionBasis }
  | { readonly useKerf: true; readonly kerfInches: number; readonly dimensionBasis: DimensionBasis };

export type PurchaseLine = {
  readonly materialId: MaterialId;
  readonly lengthIn: number;
  readonly count: number;
  readonly unitCents: number;
  readonly lineCents: number;
};

export type BoardCut = {
  readonly pieceId: string;
  readonly index: number;
  readonly of: number;
  readonly spanIn: number;
};

export type Board = {
  readonly materialId: MaterialId;
  readonly lengthIn: number;
  readonly count: number;
  readonly leftoverIn: number;
  readonly kept: boolean;
  readonly cuts: readonly BoardCut[];
};

export type BoardGroup = {
  readonly section: string;
  readonly wasteIn: number;
  readonly boards: readonly Board[];
};

export type SucceededRun = {
  readonly totalCostCents: number;
  readonly purchases: readonly PurchaseLine[];
  readonly groups: readonly BoardGroup[];
};

export type PriceGap = { readonly materialId: MaterialId; readonly lengthIn: number };

/** A finished run. A succeeded run and the three failure codes the API stores. */
export type OptimizeOutcome =
  | { readonly kind: "ok"; readonly run: SucceededRun }
  | { readonly kind: "empty-design" }
  | { readonly kind: "missing-prices"; readonly gaps: readonly PriceGap[] }
  | { readonly kind: "infeasible" };

export type OptimizeCall = OptimizeOutcome | V1Failure;

export type PurchaseView = {
  readonly label: string;
  readonly lengthLabel: string;
  readonly count: number;
  readonly unitLabel: string;
  readonly lineLabel: string;
};

export type CutView = {
  readonly label: string;
  /** "1 of 2" */
  readonly place: string;
  readonly spanLabel: string;
};

export type BoardView = {
  readonly label: string;
  readonly lengthLabel: string;
  readonly count: number;
  readonly leftoverLabel: string;
  readonly kept: boolean;
  readonly cuts: readonly CutView[];
};

export type GroupView = {
  readonly section: string;
  readonly wasteLabel: string;
  readonly boards: readonly BoardView[];
};

export type GapView = { readonly label: string; readonly lengthLabel: string };

export type OptimizeView =
  | { readonly kind: "idle" }
  | {
      readonly kind: "succeeded";
      readonly totalLabel: string;
      readonly purchases: readonly PurchaseView[];
      readonly groups: readonly GroupView[];
    }
  | { readonly kind: "missing-prices"; readonly gaps: readonly GapView[] }
  | { readonly kind: "empty-design" }
  | { readonly kind: "infeasible" };

export type OptimizeNames = {
  readonly materials: ReadonlyMap<MaterialId, string>;
  /** Piece id to piece name. */
  readonly pieces: ReadonlyMap<string, string>;
};

export function draftFromSettings(settings: UserSettings): OptimizeDraft {
  return {
    useKerf: settings.useKerf,
    kerfText: formatInches(settings.kerfInches),
    dimensionBasis: settings.dimensionBasis,
  };
}

export function requestFromDraft(
  draft: OptimizeDraft,
): { readonly kind: "ok"; readonly request: OptimizeRequest } | { readonly kind: "invalid"; readonly problem: string } {
  if (!draft.useKerf) {
    return { kind: "ok", request: { useKerf: false, dimensionBasis: draft.dimensionBasis } };
  }
  const kerf = parseInches(draft.kerfText);
  if (kerf.kind !== "ok") {
    return kerf;
  }
  return {
    kind: "ok",
    request: { useKerf: true, kerfInches: kerf.value, dimensionBasis: draft.dimensionBasis },
  };
}

export function optimizeNames(
  materials: readonly Material[],
  pieces: readonly { readonly id: string; readonly name: string }[],
): OptimizeNames {
  return {
    materials: new Map(materials.map((material) => [material.id, materialLabel(material)])),
    pieces: new Map(pieces.map((piece) => [piece.id, piece.name])),
  };
}

export function viewFromRun(outcome: OptimizeOutcome, names: OptimizeNames): OptimizeView {
  const material = (id: MaterialId) => names.materials.get(id) ?? unavailableMaterialLabel;
  switch (outcome.kind) {
    case "ok":
      return {
        kind: "succeeded",
        totalLabel: formatCents(outcome.run.totalCostCents),
        purchases: outcome.run.purchases.map((line) => ({
          label: material(line.materialId),
          lengthLabel: formatLength(line.lengthIn),
          count: line.count,
          unitLabel: formatCents(line.unitCents),
          lineLabel: formatCents(line.lineCents),
        })),
        groups: outcome.run.groups.map((group) => ({
          section: group.section,
          wasteLabel: formatLength(group.wasteIn),
          boards: group.boards.map((board) => ({
            label: material(board.materialId),
            lengthLabel: formatLength(board.lengthIn),
            count: board.count,
            leftoverLabel: formatLength(board.leftoverIn),
            kept: board.kept,
            cuts: board.cuts.map((cut) => ({
              label: names.pieces.get(cut.pieceId) ?? cut.pieceId,
              place: `${cut.index + 1} of ${cut.of}`,
              spanLabel: formatLength(cut.spanIn),
            })),
          })),
        })),
      };
    case "missing-prices":
      return {
        kind: "missing-prices",
        gaps: outcome.gaps.map((gap) => ({
          label: material(gap.materialId),
          lengthLabel: formatLength(gap.lengthIn),
        })),
      };
    case "empty-design":
    case "infeasible":
      return { kind: outcome.kind };
    default: {
      const _exhaustive: never = outcome;
      return _exhaustive;
    }
  }
}
