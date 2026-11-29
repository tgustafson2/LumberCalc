import { useRef } from "react";
import { Canvas } from "@react-three/fiber";
import { Grid, OrbitControls, TransformControls } from "@react-three/drei";
import { BoxGeometry, DoubleSide, EdgesGeometry, type Mesh } from "three";
import type { PositionIn } from "./document";
import type { PieceBox, ScenePiece } from "./scene";

// The 12 edges of a 1 in cube. Each nominal overlay scales this one geometry.
const unitBoxEdges = createUnitBoxEdges();

function createUnitBoxEdges(): EdgesGeometry {
  const unitBox = new BoxGeometry(1, 1, 1);
  const edges = new EdgesGeometry(unitBox);
  unitBox.dispose();
  return edges;
}

// A placeholder has a different color, so the user does not read its size as the physical size.
const solidColors = {
  sized: { idle: "#d8b07a", selected: "#f0d4a8" },
  "missing-material": { idle: "#b5565f", selected: "#e58f97" },
} as const satisfies Record<PieceBox["kind"], { readonly idle: string; readonly selected: string }>;

export function EditorCanvas(props: {
  readonly pieces: readonly ScenePiece[];
  readonly selectedId: string | null;
  readonly snapStepIn: number;
  readonly showNominal: boolean;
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
        {props.pieces.map((piece) => (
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
            <boxGeometry args={piece.box.solid} />
            <meshStandardMaterial
              color={solidColors[piece.box.kind][piece.id === selectedId ? "selected" : "idle"]}
              polygonOffset={props.showNominal}
              polygonOffsetFactor={1}
              polygonOffsetUnits={1}
            />
            {props.showNominal && piece.box.kind === "sized" && (
              // A child follows the solid during a gizmo drag. The overlay takes no pointer hit.
              <lineSegments geometry={unitBoxEdges} scale={piece.box.nominal} raycast={ignorePointer}>
                <lineBasicMaterial color="#8ab4f8" />
              </lineSegments>
            )}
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

function ignorePointer() {}

function positionMoved(position: { readonly x: number; readonly y: number; readonly z: number }, start: PositionIn): boolean {
  return position.x !== start[0] || position.y !== start[1] || position.z !== start[2];
}
