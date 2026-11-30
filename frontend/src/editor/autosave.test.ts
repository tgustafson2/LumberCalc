import { describe, expect, it } from "vitest";
import {
  autosaveDelayMs,
  initialAutosave,
  stepAutosave,
  type AutosaveEffect,
  type AutosaveEvent,
  type AutosaveState,
} from "./autosave";

function run(state: AutosaveState, events: readonly AutosaveEvent[]) {
  const effects: AutosaveEffect[] = [];
  let current = state;
  for (const event of events) {
    const step = stepAutosave(current, event);
    current = step.state;
    effects.push(step.effect);
  }
  return { state: current, effects };
}

const none = { type: "none" };
const schedule = { type: "schedule", delayMs: autosaveDelayMs };
const debouncedEdit: AutosaveEvent = { type: "local-edit", flush: false };
const discreteEdit: AutosaveEvent = { type: "local-edit", flush: true };

describe("stepAutosave", () => {
  it("schedules a save for a debounced edit and does not put", () => {
    const { state, effects } = run(initialAutosave(4), [debouncedEdit, debouncedEdit]);

    expect(effects).toEqual([schedule, schedule]);
    expect(state.phase).toBe("pending");
  });

  it("puts once with the current version when the timer fires", () => {
    const { state, effects } = run(initialAutosave(4), [debouncedEdit, debouncedEdit, { type: "timer" }]);

    expect(effects[2]).toEqual({ type: "put", generation: 2, version: 4 });
    expect(state.phase).toBe("inflight");
  });

  it("puts once on flush and does nothing on a later timer", () => {
    const { effects } = run(initialAutosave(4), [debouncedEdit, { type: "flush" }, { type: "timer" }]);

    expect(effects).toEqual([schedule, { type: "put", generation: 1, version: 4 }, none]);
  });

  it("does nothing on flush when no edit is pending", () => {
    const { state, effects } = run(initialAutosave(4), [{ type: "flush" }, { type: "timer" }]);

    expect(effects).toEqual([none, none]);
    expect(state.phase).toBe("synced");
  });

  it("puts at once for a discrete edit", () => {
    const { effects } = run(initialAutosave(4), [discreteEdit]);

    expect(effects).toEqual([{ type: "put", generation: 1, version: 4 }]);
  });

  it("does not put a second time while a put is in flight", () => {
    const { state, effects } = run(initialAutosave(4), [discreteEdit, discreteEdit, debouncedEdit, { type: "flush" }]);

    expect(effects.slice(1)).toEqual([none, none, none]);
    expect(state.phase).toBe("inflight");
  });

  it("stores the new version after put-ok and puts the next edit with it", () => {
    const { state, effects } = run(initialAutosave(4), [
      discreteEdit,
      { type: "put-ok", version: 5, generation: 1 },
      discreteEdit,
    ]);

    expect(effects).toEqual([{ type: "put", generation: 1, version: 4 }, none, { type: "put", generation: 2, version: 5 }]);
    expect(state.version).toBe(5);
  });

  it("is synced after put-ok when no edit came during the put", () => {
    const { state } = run(initialAutosave(4), [discreteEdit, { type: "put-ok", version: 5, generation: 1 }]);

    expect(state.phase).toBe("synced");
  });

  it("schedules again after put-ok when an edit came during the put", () => {
    const { state, effects } = run(initialAutosave(4), [
      discreteEdit,
      debouncedEdit,
      { type: "put-ok", version: 5, generation: 1 },
      { type: "timer" },
    ]);

    expect(effects.slice(2)).toEqual([schedule, { type: "put", generation: 2, version: 5 }]);
    expect(state.phase).toBe("inflight");
  });

  it("enters conflict on put-stale and does not put for a later edit", () => {
    const { state, effects } = run(initialAutosave(4), [
      discreteEdit,
      { type: "put-stale", generation: 1 },
      discreteEdit,
      debouncedEdit,
      { type: "flush" },
    ]);

    expect(effects.slice(1)).toEqual([none, none, none, none]);
    expect(state.phase).toBe("conflict");
  });

  it("stays failed on put-failed without a new effect and retries on the next edit", () => {
    const failed = run(initialAutosave(4), [discreteEdit, { type: "put-failed", generation: 1 }, { type: "timer" }]);

    expect(failed.effects.slice(1)).toEqual([none, none]);
    expect(failed.state.phase).toBe("failed");

    const retried = stepAutosave(failed.state, discreteEdit);

    expect(retried.effect).toEqual({ type: "put", generation: 2, version: 4 });
  });

  it("ignores a response whose generation is not the one in flight", () => {
    const sent = run(initialAutosave(4), [discreteEdit]).state;

    for (const event of [
      { type: "put-ok", version: 9, generation: 7 },
      { type: "put-stale", generation: 7 },
      { type: "put-failed", generation: 7 },
    ] as const) {
      expect(stepAutosave(sent, event)).toEqual({ state: sent, effect: none });
    }
  });

  it("resets the version on reload and ignores a put-ok that arrives later", () => {
    const { state, effects } = run(initialAutosave(4), [
      discreteEdit,
      { type: "reloaded", version: 8 },
      { type: "put-ok", version: 5, generation: 1 },
      discreteEdit,
    ]);

    expect(effects.slice(1)).toEqual([none, none, { type: "put", generation: 1, version: 8 }]);
    expect(state.version).toBe(8);
  });
});
