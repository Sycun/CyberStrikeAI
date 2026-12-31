/**
 * 基于 @dnd-kit 与 Semi DataTable 的共享垂直拖拽排序表格原语：
 * - 支持鼠标、触控（长按容差防误触滚动）与键盘无障碍重排（Space 拾取 -> 方向键移动 -> Space 放下）
 * - 邻项让位与松手归位统一采用 220ms + cubic-bezier(0.22, 1, 0.36, 1)，并在系统减少动态效果时自动禁用过渡
 */
import { createContext, useCallback, useContext, useMemo } from 'react';
import {
    DndContext,
    KeyboardSensor,
    PointerSensor,
    TouchSensor,
    closestCenter,
    useSensor,
    useSensors
} from '@dnd-kit/core';
import {
    SortableContext,
    arrayMove,
    sortableKeyboardCoordinates,
    useSortable,
    verticalListSortingStrategy
} from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { DataTable } from './ui';
import { useReducedMotion } from '../lib/motion';

export { arrayMove };

const SortableRowContext = createContext(null);

const SORTABLE_TRANSITION = {
    duration: 220,
    easing: 'cubic-bezier(0.22, 1, 0.36, 1)'
};

function restrictToVerticalAxis({ transform }) {
    return { ...transform, x: 0 };
}

export function SortableDragHandle({ label, disabled: handleDisabled = false }) {
    const context = useContext(SortableRowContext);
    if (!context) return null;
    const { attributes, listeners, setActivatorNodeRef, isDragging, disabled } = context;
    const isDisabled = Boolean(disabled || handleDisabled);
    return (
        <button
            type="button"
            ref={setActivatorNodeRef}
            className={`cs-drag-handle${isDragging ? ' is-dragging' : ''}`}
            disabled={isDisabled}
            aria-label={label}
            title={label}
            {...attributes}
            {...(isDisabled ? {} : listeners)}
        >
            <svg width="14" height="14" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                <circle cx="5.5" cy="3.5" r="1.25" />
                <circle cx="10.5" cy="3.5" r="1.25" />
                <circle cx="5.5" cy="8" r="1.25" />
                <circle cx="10.5" cy="8" r="1.25" />
                <circle cx="5.5" cy="12.5" r="1.25" />
                <circle cx="10.5" cy="12.5" r="1.25" />
            </svg>
        </button>
    );
}

function SortableRowInner({ rowId, disabled, reducedMotion, className = '', style, ...rest }) {
    const {
        attributes,
        listeners,
        setNodeRef,
        setActivatorNodeRef,
        transform,
        transition,
        isDragging,
        isOver
    } = useSortable({
        id: rowId,
        disabled,
        transition: reducedMotion ? null : SORTABLE_TRANSITION
    });

    const contextValue = useMemo(
        () => ({ attributes, listeners, setActivatorNodeRef, isDragging, disabled }),
        [attributes, listeners, setActivatorNodeRef, isDragging, disabled]
    );

    const mergedStyle = {
        ...style,
        transform: CSS.Translate.toString(transform),
        transition: reducedMotion ? undefined : transition,
        ...(isDragging ? { position: 'relative', zIndex: 10 } : undefined)
    };

    const rowClassName = [
        className,
        'cs-sortable-row',
        isDragging ? 'is-dragging' : '',
        isOver && !isDragging ? 'is-over' : ''
    ].filter(Boolean).join(' ');

    return (
        <SortableRowContext.Provider value={contextValue}>
            <tr {...rest} ref={setNodeRef} className={rowClassName} style={mergedStyle} />
        </SortableRowContext.Provider>
    );
}

export function SortableDataTable({
    dataSource = [],
    rowKey = 'id',
    sortable = true,
    disabled = false,
    onReorder,
    components,
    ...rest
}) {
    const reducedMotion = useReducedMotion();
    const resolveKey = useCallback(
        record => (typeof rowKey === 'function' ? rowKey(record) : record?.[rowKey]),
        [rowKey]
    );

    const itemIds = useMemo(
        () => dataSource.map(item => String(resolveKey(item) ?? '')).filter(Boolean),
        [dataSource, resolveKey]
    );

    const sensors = useSensors(
        useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
        useSensor(TouchSensor, { activationConstraint: { delay: 140, tolerance: 6 } }),
        useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates })
    );

    const handleDragEnd = useCallback(event => {
        const { active, over } = event;
        if (!active || !over || active.id === over.id) return;
        const fromIndex = itemIds.indexOf(String(active.id));
        const toIndex = itemIds.indexOf(String(over.id));
        if (fromIndex >= 0 && toIndex >= 0 && fromIndex !== toIndex) {
            onReorder?.(fromIndex, toIndex);
        }
    }, [itemIds, onReorder]);

    const BodyRow = useMemo(() => function SortableTableBodyRow(props) {
        const key = props['data-row-key'];
        if (!key || !sortable) return <tr {...props} />;
        return (
            <SortableRowInner
                {...props}
                rowId={String(key)}
                disabled={disabled}
                reducedMotion={Boolean(reducedMotion)}
            />
        );
    }, [disabled, reducedMotion, sortable]);

    if (!sortable) {
        return <DataTable dataSource={dataSource} rowKey={rowKey} components={components} {...rest} />;
    }

    const mergedComponents = {
        ...components,
        body: {
            ...(components?.body || {}),
            row: BodyRow
        }
    };

    return (
        <DndContext
            sensors={sensors}
            collisionDetection={closestCenter}
            modifiers={[restrictToVerticalAxis]}
            onDragEnd={handleDragEnd}
        >
            <SortableContext items={itemIds} strategy={verticalListSortingStrategy}>
                <DataTable
                    dataSource={dataSource}
                    rowKey={rowKey}
                    components={mergedComponents}
                    {...rest}
                />
            </SortableContext>
        </DndContext>
    );
}
