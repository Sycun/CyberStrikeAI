/** Inline HITL approval card: shows pending tools and arguments, supporting approve / reject / ignore. */
import { useMemo, useState } from 'react';
import { Button, Card, Collapse, Input, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { IconTick, IconClose } from '@douyinfe/semi-icons';
import { useT } from '../../lib/i18n';
import { formatDateTime } from '../../lib/format';
import { prettyJson } from './stream';

const { Text } = Typography;

export function parseHitlItem(item) {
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
    return {
        ...item,
        payload,
        interruptId: String(item.id || item.interruptId || ''),
        toolName: String(item.toolName || payload.toolName || ''),
        mode: String(item.mode || payload.mode || 'approval').toLowerCase(),
        args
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
                    <span>{t('chat.hitlTitle', null, "Human-in-the-loop")}</span>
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
            {argsText && (
                <Collapse className="chat-block-collapse">
                    <Collapse.Panel itemKey="1" header={<span className="chat-block-title">{t('chat.review.arguments')}</span>}>
                        <pre className="chat-pre">{argsText}</pre>
                        {data.payload.scriptSnapshot?.applicable && (
                            <details>
                                <summary>
                                    {t('hitl.scriptSnapshotTitle', null, "Script Review Snapshot")} · {data.payload.scriptSnapshot.complete ? t('hitl.scriptSnapshotComplete', null, "Complete") : t('hitl.scriptSnapshotManual', null, "Manual Verification Required")}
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
                    placeholder={t('chat.hitlComment', null, "Review note (include a reason if declining)")}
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
                        {t('chat.hitlApprove', null, "Approve")}
                    </Button>
                    <Button
                        type="danger"
                        size="small"
                        icon={<IconClose />}
                        disabled={disabled}
                        onClick={() => onReject(data, comment)}
                    >
                        {t('chat.hitlReject', null, "Reject")}
                    </Button>
                    <Button size="small" theme="borderless" disabled={disabled} onClick={() => onDismiss(data)}>
                        {t('chat.hitlDismiss', null, "Dismiss")}
                    </Button>
                </Space>
            </div>
        </Card>
    );
}
