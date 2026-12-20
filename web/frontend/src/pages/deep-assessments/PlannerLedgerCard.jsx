/** Planner hypothesis ledger, exploitation capability ledger, and five-dimension route exhaustion gate (Discovery Gate) status panel. */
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
            title: t('common.status', null, "Status"),
            dataIndex: 'status',
            width: 90,
            render: val => <Tag size="small" color={val === 'closed' ? 'grey' : 'blue'}>{val === 'closed'
                ? t('deepAssessments.graphStates.closed', null, "Closed")
                : t('deepAssessments.plannerLedger.exploring', null, "Exploring")}</Tag>
        },
        { title: t('deepAssessments.graphKinds.hypothesis', null, "Hypothesis"), dataIndex: 'hypothesis' },
        {
            title: t('deepAssessments.plannerLedger.closeReason', null, "Close reason / reopen basis"),
            width: 260,
            render: (_, row) => row.reopen_reason
                ? t('deepAssessments.plannerLedger.reopenPrefix', { reason: row.reopen_reason }, "Reopen: {{reason}}")
                : (row.close_reason || row.direction || '—')
        }
    ];

    const capColumns = [
        {
            title: t('common.status', null, "Status"),
            dataIndex: 'status',
            width: 110,
            render: (val, row) => {
                if (val === 'held') {
                    return <Tag size="small" color={row.verified ? 'green' : 'amber'}>{row.verified
                        ? t('deepAssessments.plannerLedger.heldVerified', null, "Held (verified)")
                        : t('deepAssessments.plannerLedger.heldPending', null, "Held (pending verification)")}</Tag>;
                }
                if (val === 'closed') return <Tag size="small" color="grey">{t('deepAssessments.plannerLedger.unreachable', null, "Unreachable")}</Tag>;
                return <Tag size="small" color="cyan">{t('deepAssessments.graphStates.required', null, "Required")}</Tag>;
            }
        },
        {
            title: t('deepAssessments.plannerLedger.subjectActionObject', null, "Subject · Action → Object"),
            render: (_, row) => <Text strong>{`${row.holder} · ${row.verb} → ${row.object}`}</Text>
        },
        { title: t('deepAssessments.plannerLedger.verifyBasis', null, "Verification basis"), dataIndex: 'evidence_note', render: val => val || '—' }
    ];

    const discColumns = [
        { title: t('deepAssessments.plannerLedger.targetSurface', null, "Target surface"), dataIndex: 'surface', width: 200 },
        {
            title: t('deepAssessments.plannerLedger.fiveDimStatus', null, "Five-dimension verification status"),
            dataIndex: 'complete',
            width: 120,
            render: val => <Tag size="small" color={val ? 'green' : 'amber'}>{val
                ? t('deepAssessments.plannerLedger.allFive', null, "All five present")
                : t('deepAssessments.plannerLedger.someMissing', null, "Items missing")}</Tag>
        },
        {
            title: t('deepAssessments.plannerLedger.discoveryColumns', null, "Wordlist / Nested / Parameters / Methods / Static review"),
            render: (_, row) => (
                <Text size="small" type="tertiary">
                    {t('deepAssessments.plannerLedger.discoveryLine', {
                        wordlist: row.wordlist || '—',
                        entries: row.entries_tested || 0,
                        nested: (row.nested_paths || []).length,
                        params: (row.parameters_tested || []).length,
                        methods: (row.method_matrix || []).join('/'),
                        docs: (row.static_docs_js || []).length
                    }, "Wordlist {{wordlist}}({{entries}}) · Nested {{nested}} · Parameters {{params}} · Methods {{methods}} · JS/docs {{docs}}")}
                </Text>
            )
        }
    ];

    return (
        <SectionCard
            title={t('deepAssessments.plannerLedger.title', null, "Planner dual ledgers and route discovery gate")}
            description={t('deepAssessments.plannerLedger.description', null, "Closed hypotheses prevent futile retries in the same direction; claiming the route space is exhausted requires all five discovery artifacts.")}
            extra={(
                <Space>
                    <Tag color={policy === 'strict' ? 'red' : 'blue'}>
                        {policy === 'strict'
                            ? t('deepAssessments.plannerLedger.policyStrict', null, "Capability ledger: Strict gate")
                            : t('deepAssessments.plannerLedger.policyShadow', null, "Capability ledger: Shadow guidance")}
                    </Tag>
                    <Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, "Refresh")}</Button>
                </Space>
            )}
        >
            <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
            <div className="assessment-tab assessment-coverage">
                <Space wrap>
                    <Tag color="blue">{t('deepAssessments.plannerLedger.openHypotheses', { count: openHyps }, "Open hypotheses · {{count}}")}</Tag>
                    <Tag color="grey">{t('deepAssessments.plannerLedger.closedHypotheses', { count: closedHyps }, "Closed hypotheses · {{count}}")}</Tag>
                    <Tag color="green">{t('deepAssessments.plannerLedger.verifiedCapabilities', { verified: verifiedCaps, total: capabilities.length }, "Verified capabilities · {{verified}} / {{total}}")}</Tag>
                    <Tag color="purple">{t('deepAssessments.plannerLedger.discoveryArtifacts', { count: discoveries.length }, "Route discovery artifacts · {{count}}")}</Tag>
                </Space>
                {hypotheses.length > 0 ? (
                    <section>
                        <Text strong>{t('deepAssessments.plannerLedger.hypothesisLedger', null, "Hypothesis ledger (Hypotheses)")}</Text>
                        <DataTable columns={hypColumns} dataSource={hypotheses} rowKey="id" pagination={hypotheses.length > 6 ? undefined : false} />
                    </section>
                ) : null}
                {capabilities.length > 0 ? (
                    <section>
                        <Text strong>{t('deepAssessments.plannerLedger.capabilityLedger', null, "Exploitation capability ledger (Capabilities)")}</Text>
                        <DataTable columns={capColumns} dataSource={capabilities} rowKey="id" pagination={capabilities.length > 6 ? undefined : false} />
                    </section>
                ) : null}
                {discoveries.length > 0 ? (
                    <section>
                        <Text strong>{t('deepAssessments.plannerLedger.discoveryLedger', null, "Five-dimension route discovery artifacts (Discovery Gate)")}</Text>
                        <DataTable columns={discColumns} dataSource={discoveries} rowKey="surface" pagination={false} />
                    </section>
                ) : null}
                {!resource.loading && hypotheses.length === 0 && capabilities.length === 0 && discoveries.length === 0 ? (
                    <Text type="tertiary">{t('deepAssessments.plannerLedger.emptyHint', null, "Hypotheses, capabilities, or route enumeration artifacts produced by the planner and execution steps are shown here.")}</Text>
                ) : null}
            </div>
        </SectionCard>
    );
}
