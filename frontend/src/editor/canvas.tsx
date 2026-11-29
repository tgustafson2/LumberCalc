import { useRef } from "react";
import { Canvas } from "@react-three/fiber";
import { Grid, OrbitControls, TransformControls } from "@react-three/drei";
import { DoubleSide, type Mesh } from "three";
import type { DesignDocument } from "../api";
import type { PositionIn } from "./document";
import { scenePieces } from "./scene";

export function EditorCanvas(props: {
  readonly document: DesignDocument;
  readonly selectedId: string | null;
  readonly snapStepIn: number;
  readonly onSelect: (id: string | null) => void;
  readonly onMove: (id: string, positionIn: PositionIn) => void;
}) {
  const { selectedId } = props;
  const selectedRef = useRef<Mesh>(null!);
  // R3F drops a hit that has no pointer handler, then treats a short click as empty space.
  // The gizmo handles have no handler. mouseDown means the control raycast hit a handle.
  // The click event runs after pointerup, so the flag stays set until the next frame.
  const gizmoHeld = useRef(false);
  const dragStart = useRef<PositionIn | null>(null);
  return (
    <div className="editor-canvas">
      <Canvas
        camera={{ position: [48, 36, 48], fov: 50 }}
        onPointerMissed={() => {
          if (gizmoHeld.current) {
            return;
          }
          props.onSelect(null);
        }}
      >
        <color attach="background" args={["#1e1e1e"]} />
        <ambientLight intensity={0.5} />
        <directionalLight position={[50, 100, 50]} intensity={1} />
        <Grid
          infiniteGrid
          cellSize={1}
          sectionSize={12}
          cellColor="#3a3a3a"
          sectionColor="#6e6e6e"
          fadeDistance={200}
          side={DoubleSide}
        />
        {scenePieces(props.document).map((piece) => (
          <mesh
            key={piece.id}
            ref={piece.id === selectedId ? selectedRef : undefined}
            position={piece.positionIn}
            quaternion={piece.quaternion}
            onClick={(event) => {
              event.stopPropagation();
              props.onSelect(piece.id);
            }}
          >
            {/* The 1 in by 1 in cross-section is a placeholder until the material size is read. */}
            <boxGeometry args={[piece.lengthIn, 1, 1]} />
            <meshStandardMaterial color={piece.id === selectedId ? "#f0d4a8" : "#d8b07a"} />
          </mesh>
        ))}
        {selectedId !== null && (
          // The key makes the control attach again when the selection moves to another mesh.
          <TransformControls
            key={selectedId}
            object={selectedRef}
            mode="translate"
            space="world"
            translationSnap={props.snapStepIn}
            onMouseDown={() => {
              gizmoHeld.current = true;
              const mesh = selectedRef.current;
              dragStart.current =
                mesh === null || mesh === undefined ? null : [mesh.position.x, mesh.position.y, mesh.position.z];
            }}
            onMouseUp={() => {
              const mesh = selectedRef.current;
              const start = dragStart.current;
              if (mesh !== null && mesh !== undefined && start !== null && positionMoved(mesh.position, start)) {
                props.onMove(selectedId, [mesh.position.x, mesh.position.y, mesh.position.z]);
              }
              requestAnimationFrame(() => {
                gizmoHeld.current = false;
              });
            }}
          />
        )}
        <OrbitControls makeDefault enableRotate enablePan enableZoom />
      </Canvas>
    </div>
  );
}

function positionMoved(position: { readonly x: number; readonly y: number; readonly z: number }, start: PositionIn): boolean {
  return position.x !== start[0] || position.y !== start[1] || position.z !== start[2];
}
