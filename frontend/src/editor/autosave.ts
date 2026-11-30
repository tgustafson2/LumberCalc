export const autosaveDelayMs = 750;

export type SavePhase = "synced" | "pending" | "inflight" | "conflict" | "failed";

/** generation counts local edits. sentGeneration is the generation of the one PUT in flight. */
export type AutosaveState = {
  readonly version: number;
  readonly phase: SavePhase;
  readonly generation: number;
  readonly sentGeneration: number | null;
};

export type AutosaveEvent =
  | { readonly type: "local-edit"; readonly flush: boolean }
  | { readonly type: "flush" }
  | { readonly type: "timer" }
  | { readonly type: "put-ok"; readonly version: number; readonly generation: number }
  | { readonly type: "put-stale"; readonly generation: number }
  | { readonly type: "put-failed"; readonly generation: number }
  | { readonly type: "reloaded"; readonly version: number };

export type AutosaveEffect =
  | { readonly type: "none" }
  | { readonly type: "schedule"; readonly delayMs: number }
  | { readonly type: "put"; readonly generation: number; readonly version: number };

export type AutosaveStep = { readonly state: AutosaveState; readonly effect: AutosaveEffect };

const none: AutosaveEffect = { type: "none" };
const schedule: AutosaveEffect = { type: "schedule", delayMs: autosaveDelayMs };

export function initialAutosave(version: number): AutosaveState {
  return { version, phase: "synced", generation: 0, sentGeneration: null };
}

/** True when the screen holds edits that the server does not have. A conflict is not unsaved. */
export function isUnsaved(phase: SavePhase): boolean {
  return phase === "pending" || phase === "inflight" || phase === "failed";
}

export function stepAutosave(state: AutosaveState, event: AutosaveEvent): AutosaveStep {
  switch (event.type) {
    case "local-edit": {
      if (state.phase === "conflict") {
        return { state, effect: none };
      }
      const edited = { ...state, generation: state.generation + 1 };
      if (state.phase === "inflight") {
        return { state: edited, effect: none };
      }
      if (event.flush) {
        return send(edited);
      }
      return { state: { ...edited, phase: "pending" }, effect: schedule };
    }
    case "flush":
    case "timer":
      return state.phase === "pending" ? send(state) : { state, effect: none };
    case "put-ok": {
      if (event.generation !== state.sentGeneration) {
        return { state, effect: none };
      }
      const saved = { ...state, version: event.version, sentGeneration: null };
      if (state.generation === event.generation) {
        return { state: { ...saved, phase: "synced" }, effect: none };
      }
      return { state: { ...saved, phase: "pending" }, effect: schedule };
    }
    case "put-stale":
      if (event.generation !== state.sentGeneration) {
        return { state, effect: none };
      }
      return { state: { ...state, phase: "conflict", sentGeneration: null }, effect: none };
    case "put-failed":
      if (event.generation !== state.sentGeneration) {
        return { state, effect: none };
      }
      return { state: { ...state, phase: "failed", sentGeneration: null }, effect: none };
    case "reloaded":
      return { state: initialAutosave(event.version), effect: none };
    default: {
      const _exhaustive: never = event;
      return _exhaustive;
    }
  }
}

function send(state: AutosaveState): AutosaveStep {
  return {
    state: { ...state, phase: "inflight", sentGeneration: state.generation },
    effect: { type: "put", generation: state.generation, version: state.version },
  };
}
