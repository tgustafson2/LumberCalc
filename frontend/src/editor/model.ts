import { isNotFound, type Design, type DesignId, type Material, type V1Client, type V1Failure } from "../api";

export type EditorModel =
  | {
      readonly kind: "ready";
      readonly design: Design;
      readonly materials: readonly Material[];
      readonly materialsFailure: V1Failure | null;
    }
  | { readonly kind: "absent" }
  | V1Failure;

/** A materials failure does not block the canvas. Existing pieces can still move. */
export async function loadEditor(
  api: V1Client,
  designIdParam: string,
  signal: AbortSignal,
): Promise<EditorModel> {
  const trimmed = designIdParam.trim();
  if (trimmed.length === 0) {
    return { kind: "absent" };
  }
  const result = await api.getDesign(trimmed as DesignId, { signal });
  if (result.kind !== "ok") {
    return isNotFound(result) ? { kind: "absent" } : result;
  }
  const materials = await api.listMaterials({ signal });
  if (materials.kind !== "ok") {
    return { kind: "ready", design: result.value, materials: [], materialsFailure: materials };
  }
  return { kind: "ready", design: result.value, materials: materials.value, materialsFailure: null };
}
