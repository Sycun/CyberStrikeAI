import { Button, Space, Switch, Tag } from '@douyinfe/semi-ui';
import { IconArrowDown, IconArrowUp, IconDelete, IconEdit, IconEyeOpened } from '@douyinfe/semi-icons';
import { SortableDataTable, SortableDragHandle } from '../../components/SortableTable';
import { useT } from '../../lib/i18n';
import { ruleName } from './utils';
import { describePattern } from './patterns';

function RowAction({ label, name, ...props }) {
    return <Button size="small" type="tertiary" theme="borderless" title={label} aria-label={`${label} ${name}`} {...props} />;
}

export default function RuleList({ rules, saved, canWrite, disabled, onToggle, onEdit, onMove, onReorder, onDelete }) {
    const t = useT();
    const original = new Map(saved.map(rule => [rule.id, rule]));
    const rows = rules.map((rule, index) => {
        const { mode, value, preset } = describePattern(rule.pattern);
        const before = original.get(rule.id);
        return {
            ...rule, index, mode, name: ruleName(t, rule),
            summary: preset ? t(`toolGuard.${preset}`) : value,
            added: !before,
            modified: before && JSON.stringify(before) !== JSON.stringify(rule)
        };
    });
    const canDrag = Boolean(canWrite && onReorder);
    const columns = [
        {
            title: t('toolGuard.order'), dataIndex: 'index', width: canDrag ? 84 : 68, align: 'center',
            render: (index, row) => (
                <span className="tool-guard-order-cell">
                    {canDrag && (
                        <SortableDragHandle
                            label={`${t('toolGuard.dragReorder')} ${row.name}`}
                            disabled={disabled || rules.length <= 1}
                        />
                    )}
                    <span className="tool-guard-order">{String(index + 1).padStart(2, '0')}</span>
                </span>
            )
        },
        {
            title: t('toolGuard.ruleName'), dataIndex: 'name', width: '22%',
            render: (name, row) => (
                <div className="tool-guard-name">
                    <strong title={name}>{name}</strong>
                    {row.added && <Tag color="blue" size="small">{t('toolGuard.ruleNew')}</Tag>}
                    {row.modified && <Tag color="amber" size="small">{t('toolGuard.ruleModified')}</Tag>}
                </div>
            )
        },
        {
            title: t('toolGuard.matchType'), dataIndex: 'mode', width: 116,
            render: mode => <Tag color={mode === 'preset' ? 'blue' : 'grey'}>{t(`toolGuard.${mode}`)}</Tag>
        },
        {
            title: t('toolGuard.matchValue'), dataIndex: 'summary',
            render: (summary, row) => (
                <span className="tool-guard-summary" data-mode={row.mode} dir="auto" title={summary}>{summary}</span>
            )
        },
        {
            title: t('toolGuard.ruleEnabled'), dataIndex: 'enabled', width: 86, align: 'center',
            render: (enabled, row) => (
                <Switch size="small" checked={enabled} disabled={!canWrite || disabled}
                    aria-label={`${t('toolGuard.ruleEnabled')} ${row.name}`}
                    onChange={next => onToggle(row.index, next)} />
            )
        },
        {
            title: t('common.actions'), dataIndex: 'id', width: canWrite ? 170 : 100, align: 'right',
            render: (_, { index, name }) => (
                <Space spacing={4}>
                    {canWrite && <>
                        <RowAction label={t('toolGuard.moveUp')} name={name} icon={<IconArrowUp />}
                            disabled={disabled || index === 0} onClick={() => onMove(index, -1)} />
                        <RowAction label={t('toolGuard.moveDown')} name={name} icon={<IconArrowDown />}
                            disabled={disabled || index === rules.length - 1} onClick={() => onMove(index, 1)} />
                    </>}
                    <RowAction label={canWrite ? t('common.edit') : t('common.view')} name={name}
                        icon={canWrite ? <IconEdit /> : <IconEyeOpened />} type="primary"
                        disabled={disabled} onClick={() => onEdit(index)} />
                    {canWrite && <RowAction label={t('toolGuard.deleteRule')} name={name} icon={<IconDelete />} type="danger"
                        disabled={disabled} onClick={() => onDelete(index)} />}
                </Space>
            )
        }
    ];
    return (
        <SortableDataTable
            className="tool-guard-list"
            dataSource={rows}
            columns={columns}
            sortable={canDrag}
            disabled={disabled || rules.length <= 1}
            onReorder={onReorder}
            tableLayout="fixed"
            pagination={false}
            emptyText={t('toolGuard.emptyRules')}
        />
    );
}
