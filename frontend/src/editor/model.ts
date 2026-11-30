import {
  isNotFound,
  isStaleVersion,
  type Design,
  type DesignDocument,
  type DesignId,
  type Material,
  type V1Client,
  type V1Failure,
} from "../api";
import { documentToSave } from "./document";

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

export type SaveEditorResult = { readonly kind: "saved"; readonly version: number } | { readonly kind: "stale" } | V1Failure;

/** The PUT replaces name and description too, so the caller sends the values it loaded. */
export async function saveEditorDocument(
  api: V1Client,
  design: Pick<Design, "id" | "name" | "description" | "version">,
  document: DesignDocument,
  signal?: AbortSignal,
): Promise<SaveEditorResult> {
  const result = await api.replaceDesign(
    design.id,
    {
      name: design.name,
      description: design.description,
      document: documentToSave(document),
      version: design.version,
    },
    { signal },
  );
  if (result.kind === "ok") {
    return { kind: "saved", version: result.value.version };
  }
  return isStaleVersion(result) ? { kind: "stale" } : result;
}
