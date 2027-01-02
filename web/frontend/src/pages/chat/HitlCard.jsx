/** 内联 HITL 审批卡：显示待审批工具与参数，支持批准 / 拒绝 / 忽略。 */
import { useMemo, useState } from 'react';
import { Button, Card, Collapse, Input, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconTick, IconClose } from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { formatDateTime } from '../../lib/format';
import { prettyJson } from './stream';

const { Text } = Typography;

function parseHitlItem(item) {
    if (!item) return null;
    let payload = item.payload;
    if (typeof payload === 'string') {
        try {
            payload = JSON.parse(payload);
        } catch (error) {
            payload = null;
        }
    }
    if (!payload || typeof payload !== 'object') payload = {};
    const args = payload.argumentsObj && typeof payload.argumentsObj === 'object'
        ? payload.argumentsObj
        : (payload.arguments || null);
    const effectiveCommand = String(
        payload.effectiveCommand
        || payload.effective_command
        || (args && typeof args === 'object' ? (args.command || args.cmd || '') : '')
        || ''
    ).trim();
    const primaryTarget = args && typeof args === 'object'
        ? String(args.target || args.url || args.host || args.domain || args.path || '').trim()
        : '';
    return {
        ...item,
        payload,
        interruptId: String(item.id || item.interruptId || ''),
        toolName: String(item.toolName || payload.toolName || ''),
        mode: String(item.mode || payload.mode || 'approval').toLowerCase(),
        args,
        effectiveCommand,
        primaryTarget
    };
}

export default function HitlCard({ item, busy, readOnly, onApprove, onReject, onDismiss }) {
    const t = useT();
    const data = useMemo(() => parseHitlItem(item), [item]);
    const [comment, setComment] = useState('');
    if (!data) return null;
    const argsText = prettyJson(data.args, 4000);
    const modeLabel = t(`chat.review.${data.mode}`, null, data.mode);
    const disabled = readOnly || busy || !data.interruptId;
    return (
        <Card
            className="chat-hitl-card"
            bordered
            title={(
                <span className="chat-hitl-title">
                    <span>{t('chat.hitlTitle', null, '人工审批')}</span>
                    <Tag size="small" color="orange" shape="circle">{modeLabel}</Tag>
                    <span className="chat-hitl-tool">{data.toolName || t('chat.unknownTool')}</span>
                </span>
            )}
            headerExtraContent={(
                <Text type="tertiary" size="small">
                    {data.createdAt ? formatDateTime(data.createdAt) : ''}
                </Text>
            )}
        >
            <div className="chat-hitl-meta">
                {data.reviewer && <Text type="tertiary" size="small">{t('chat.review.reviewer', { name: data.reviewer === 'audit_agent' ? t('hitl.reviewerAgent') : t('hitl.reviewerHuman') })}</Text>}
                {data.expiresAt && <Text type="tertiary" size="small">{t('chat.review.expires', { date: formatDateTime(data.expiresAt) })}</Text>}
                {data.conversationId && <Text type="tertiary" size="small">{t('chat.review.conversation', { id: String(data.conversationId).slice(0, 8) })}</Text>}
            </div>
            {(data.effectiveCommand || data.primaryTarget) && (
                <div className="chat-hitl-effective-box" style={{ marginBottom: 8, padding: '6px 10px', borderRadius: 6, background: 'var(--semi-color-fill-0)' }}>
                    {data.primaryTarget && (
                        <div>
                            <Text type="tertiary" size="small">{t('chat.review.targetLabel', null, '作用目标')}: </Text>
                            <Text code size="small">{data.primaryTarget}</Text>
                        </div>
                    )}
                    {data.effectiveCommand && (
                        <div style={{ marginTop: data.primaryTarget ? 4 : 0 }}>
                            <Text type="tertiary" size="small">{t('chat.review.effectiveCommand', null, '实际执行命令')}: </Text>
                            <pre className="chat-pre" style={{ margin: '4px 0 0' }}>{data.effectiveCommand}</pre>
                        </div>
                    )}
                </div>
            )}
            {argsText && (
                <Collapse className="chat-block-collapse">
                    <Collapse.Panel itemKey="1" header={<span className="chat-block-title">{t('chat.review.arguments')}</span>}>
                        <pre className="chat-pre">{argsText}</pre>
                        {data.payload.scriptSnapshot?.applicable && (
                            <details>
                                <summary>
                                    {t('hitl.scriptSnapshotTitle', null, '脚本审查快照')} · {data.payload.scriptSnapshot.complete ? t('hitl.scriptSnapshotComplete', null, '完整') : t('hitl.scriptSnapshotManual', null, '需人工核对')}
                                </summary>
                                <pre className="chat-pre">
                                    {[data.payload.scriptSnapshot.path, data.payload.scriptSnapshot.sha256, data.payload.scriptSnapshot.problem, data.payload.scriptSnapshot.content].filter(Boolean).join('\n')}
                                </pre>
                            </details>
                        )}
                    </Collapse.Panel>
                </Collapse>
            )}
            <div className="chat-hitl-actions">
                <Input
                    size="small"
                    placeholder={t('chat.hitlComment', null, '审批备注（拒绝时建议填写原因）')}
                    disabled={readOnly}
                    value={comment}
                    onChange={setComment}
                    className="chat-hitl-comment"
                />
                <Space>
                    <Button
                        theme="solid"
                        size="small"
                        icon={<IconTick />}
                        disabled={disabled}
                        onClick={() => onApprove(data, comment)}
                    >
                        {t('chat.hitlApprove', null, '批准')}
                    </Button>
                    <Button
                        type="danger"
                        size="small"
                        icon={<IconClose />}
                        disabled={disabled}
                        onClick={() => onReject(data, comment)}
                    >
                        {t('chat.hitlReject', null, '拒绝')}
                    </Button>
                    <Button size="small" theme="borderless" disabled={disabled} onClick={() => onDismiss(data)}>
                        {t('chat.hitlDismiss', null, '忽略')}
                    </Button>
                </Space>
            </div>
        </Card>
    );
}
