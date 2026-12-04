import { useState, type ComponentProps, type ReactNode } from "react";
import { closestCenter, DndContext, KeyboardSensor, MouseSensor, TouchSensor, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { arrayMove, SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { toastError } from "@/lib/errors";

function readOrder(key: string): string[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(key) ?? "[]");
    return Array.isArray(saved) && saved.every((value) => typeof value === "string") ? saved : [];
  } catch {
    return [];
  }
}

export function useListOrder<T>(storageKey: string, items: T[], id: (item: T) => string) {
  const [order, setOrder] = useState(() => readOrder(storageKey));
  const positions = new Map(order.map((key, index) => [key, index]));
  const rows = [...items].sort((a, b) =>
    (positions.get(id(a)) ?? order.length) - (positions.get(id(b)) ?? order.length),
  );

  function saveOrder(next: string[]) {
    setOrder(next);
    try {
      localStorage.setItem(storageKey, JSON.stringify(next));
    } catch (error) {
      toastError(error, "无法保存排序");
    }
  }

  return { rows, saveOrder };
}

export function SortableList({ ids, onReorder, children }: {
  ids: string[];
  onReorder: (ids: string[]) => void;
  children: ReactNode;
}) {
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 5 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 200, tolerance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );
  function finishDrag({ active, over }: DragEndEvent) {
    if (!over || active.id === over.id) return;
    const from = ids.indexOf(String(active.id));
    const to = ids.indexOf(String(over.id));
    if (from >= 0 && to >= 0) onReorder(arrayMove(ids, from, to));
  }

  return (
    <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={finishDrag}>
      <SortableContext items={ids} strategy={verticalListSortingStrategy}>{children}</SortableContext>
    </DndContext>
  );
}

export function useSortableRow(id: string, canSort: boolean) {
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } =
    useSortable({ id, disabled: !canSort });
  const activator: ComponentProps<"button"> | undefined = canSort
    ? { ref: setActivatorNodeRef, ...attributes, ...listeners }
    : undefined;
  return {
    ref: setNodeRef,
    style: { transform: transform ? CSS.Translate.toString({ ...transform, x: 0 }) : undefined, transition },
    isDragging,
    activator,
  };
}
