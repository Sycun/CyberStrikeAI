/** Planner 假设账本、利用能力账本与五维路由穷尽门禁（Discovery Gate）状态面板。 */
import { Button, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { useResource } from '../../components/hooks';
import { DataTable, ErrorBanner, SectionCard } from '../../components/ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';

const { Text } = Typography;

export default function PlannerLedgerCard({ id, reloadToken }) {
    const t = useT();
    const resource = useResource(() => api.get(`/deep-assessments/${id}/ledger`), [id, reloadToken]);
    const data = resource.data;
    const hypotheses = data?.hypotheses || [];
    const capabilities = data?.capabilities || [];
    const discoveries = data?.discovery_artifacts || [];
    const policy = data?.capability_policy || 'shadow';

    const openHyps = hypotheses.filter(item => item.status === 'open').length;
    const closedHyps = hypotheses.filter(item => item.status === 'closed').length;
    const verifiedCaps = capabilities.filter(item => item.status === 'held' && item.verified).length;

    const hypColumns = [
        {
            title: t('common.status', null, '状态'),
            dataIndex: 'status',
            width: 90,
            render: val => <Tag size="small" color={val === 'closed' ? 'grey' : 'blue'}>{val === 'closed'
                ? t('deepAssessments.graphStates.closed', null, '已关闭')
                : t('deepAssessments.plannerLedger.exploring', null, '探索中')}</Tag>
        },
        { title: t('deepAssessments.graphKinds.hypothesis', null, '规划假设'), dataIndex: 'hypothesis' },
        {
            title: t('deepAssessments.plannerLedger.closeReason', null, '关闭原因 / 重开依据'),
            width: 260,
            render: (_, row) => row.reopen_reason
                ? t('deepAssessments.plannerLedger.reopenPrefix', { reason: row.reopen_reason }, `重开：${row.reopen_reason}`)
                : (row.close_reason || row.direction || '—')
        }
    ];

    const capColumns = [
        {
            title: t('common.status', null, '状态'),
            dataIndex: 'status',
            width: 110,
            render: (val, row) => {
                if (val === 'held') {
                    return <Tag size="small" color={row.verified ? 'green' : 'amber'}>{row.verified
                        ? t('deepAssessments.plannerLedger.heldVerified', null, '已验证持有')
                        : t('deepAssessments.plannerLedger.heldPending', null, '持有待证')}</Tag>;
                }
                if (val === 'closed') return <Tag size="small" color="grey">{t('deepAssessments.plannerLedger.unreachable', null, '不可达')}</Tag>;
                return <Tag size="small" color="cyan">{t('deepAssessments.graphStates.required', null, '待获取')}</Tag>;
            }
        },
        {
            title: t('deepAssessments.plannerLedger.subjectActionObject', null, '主体 · 动作 → 客体'),
            render: (_, row) => <Text strong>{`${row.holder} · ${row.verb} → ${row.object}`}</Text>
        },
        { title: t('deepAssessments.plannerLedger.verifyBasis', null, '验证依据'), dataIndex: 'evidence_note', render: val => val || '—' }
    ];

    const discColumns = [
        { title: t('deepAssessments.plannerLedger.targetSurface', null, '目标面'), dataIndex: 'surface', width: 200 },
        {
            title: t('deepAssessments.plannerLedger.fiveDimStatus', null, '五维核验状态'),
            dataIndex: 'complete',
            width: 120,
            render: val => <Tag size="small" color={val ? 'green' : 'amber'}>{val
                ? t('deepAssessments.plannerLedger.allFive', null, '五项齐全')
                : t('deepAssessments.plannerLedger.someMissing', null, '尚有缺项')}</Tag>
        },
        {
            title: t('deepAssessments.plannerLedger.discoveryColumns', null, '字典 / 嵌套 / 参数 / 方法 / 静态审查'),
            render: (_, row) => (
                <Text size="small" type="tertiary">
                    {t('deepAssessments.plannerLedger.discoveryLine', {
                        wordlist: row.wordlist || '—',
                        entries: row.entries_tested || 0,
                        nested: (row.nested_paths || []).length,
                        params: (row.parameters_tested || []).length,
                        methods: (row.method_matrix || []).join('/'),
                        docs: (row.static_docs_js || []).length
                    }, `字典 ${row.wordlist || '—'}(${row.entries_tested || 0}) · 嵌套 ${(row.nested_paths || []).length} · 参数 ${(row.parameters_tested || []).length} · 方法 ${(row.method_matrix || []).join('/')} · JS/文档 ${(row.static_docs_js || []).length}`)}
                </Text>
            )
        }
    ];

    return (
        <SectionCard
            title={t('deepAssessments.plannerLedger.title', null, '规划双账本与路由发现门禁')}
            description={t('deepAssessments.plannerLedger.description', null, '已关闭假设阻止同方向无效打转；宣称路由空间穷尽须集齐五项发现工件。')}
            extra={(
                <Space>
                    <Tag color={policy === 'strict' ? 'red' : 'blue'}>
                        {policy === 'strict'
                            ? t('deepAssessments.plannerLedger.policyStrict', null, '能力账本：Strict 强门禁')
                            : t('deepAssessments.plannerLedger.policyShadow', null, '能力账本：Shadow 引导')}
                    </Tag>
                    <Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, '刷新')}</Button>
                </Space>
            )}
        >
            <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
            <div className="assessment-tab assessment-coverage">
                <Space wrap>
                    <Tag color="blue">{t('deepAssessments.plannerLedger.openHypotheses', { count: openHyps }, `开启假设 · ${openHyps}`)}</Tag>
                    <Tag color="grey">{t('deepAssessments.plannerLedger.closedHypotheses', { count: closedHyps }, `已关闭假设 · ${closedHyps}`)}</Tag>
                    <Tag color="green">{t('deepAssessments.plannerLedger.verifiedCapabilities', { verified: verifiedCaps, total: capabilities.length }, `已验证利用能力 · ${verifiedCaps} / ${capabilities.length}`)}</Tag>
                    <Tag color="purple">{t('deepAssessments.plannerLedger.discoveryArtifacts', { count: discoveries.length }, `路由发现工件 · ${discoveries.length}`)}</Tag>
                </Space>
                {hypotheses.length > 0 ? (
                    <section>
                        <Text strong>{t('deepAssessments.plannerLedger.hypothesisLedger', null, '假设账本（Hypotheses）')}</Text>
                        <DataTable columns={hypColumns} dataSource={hypotheses} rowKey="id" pagination={hypotheses.length > 6 ? undefined : false} />
                    </section>
                ) : null}
                {capabilities.length > 0 ? (
                    <section>
                        <Text strong>{t('deepAssessments.plannerLedger.capabilityLedger', null, '利用能力账本（Capabilities）')}</Text>
                        <DataTable columns={capColumns} dataSource={capabilities} rowKey="id" pagination={capabilities.length > 6 ? undefined : false} />
                    </section>
                ) : null}
                {discoveries.length > 0 ? (
                    <section>
                        <Text strong>{t('deepAssessments.plannerLedger.discoveryLedger', null, '五维路由发现工件（Discovery Gate）')}</Text>
                        <DataTable columns={discColumns} dataSource={discoveries} rowKey="surface" pagination={false} />
                    </section>
                ) : null}
                {!resource.loading && hypotheses.length === 0 && capabilities.length === 0 && discoveries.length === 0 ? (
                    <Text type="tertiary">{t('deepAssessments.plannerLedger.emptyHint', null, '规划器与执行步骤产生假设、能力或路由枚举工件后在此展示。')}</Text>
                ) : null}
            </div>
        </SectionCard>
    );
}
