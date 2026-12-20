import { Button, Tag, Typography } from '@douyinfe/semi-ui';
import { formatDateTime } from '../../lib/format';
import { statusText } from './labels';

const { Text, Paragraph } = Typography;
const PREVIEW_LIMIT = 6;

export default function GraphBrief({ task, t, onIntent, onGoIntents }) {
    const steps = task.steps || [];
    const titles = new Map(steps.map(step => [step.id, step.title || step.id]));
    const completed = steps.filter(step => step.status === 'completed').length;
    const summary = task.summary?.trim();
    const countsLabel = steps.length
        ? t('deepAssessments.graphPanel.briefCounts', { total: steps.length, completed }, "{{total}} intents · {{completed}} completed")
        : t('deepAssessments.graphPanel.briefNoIntents', null, "No intents yet");

    return (
        <details className="assessment-graph-brief">
            <summary>
                <Text strong>{t('deepAssessments.graphPanel.briefTitle', null, "Objective breakdown & stage summary")}</Text>
                <Text type="tertiary" size="small" className="assessment-graph-brief-counts">
                    {countsLabel}
                </Text>
            </summary>
            <div className="assessment-graph-brief-grid">
                <section className="assessment-graph-brief-content">
                    <Text strong>{t('deepAssessments.objective', null, "Objective")}</Text>
                    <Paragraph className="assessment-pre">{task.objective || task.name || '—'}</Paragraph>
                    {steps.length ? (
                        <>
                            <ul className="assessment-graph-intents" aria-label={t('deepAssessments.graphPanel.briefBreakdown', null, "Objective breakdown")}>
                                {steps.slice(-PREVIEW_LIMIT).map(step => {
                                    const dependencies = (step.depends_on || []).map(id => titles.get(id) || id);
                                    const depsPreview = dependencies.slice(0, 2).join(', ');
                                    const depsText = dependencies.length > 2
                                        ? t('deepAssessments.graphPanel.briefDepsMore', { deps: depsPreview, total: dependencies.length }, "Upstream · {{deps}} (+{{total}} total)")
                                        : t('deepAssessments.graphPanel.briefDeps', { deps: depsPreview }, "Upstream · {{deps}}");
                                    return (
                                        <li key={step.id}>
                                            <div className="assessment-graph-intent-head">
                                                <Button size="small" theme="borderless" onClick={() => onIntent(step.id)} title={titles.get(step.id)}>
                                                    {titles.get(step.id)}
                                                </Button>
                                                {step.status ? <Tag size="small">{statusText(t, step.status)}</Tag> : null}
                                            </div>
                                            {dependencies.length ? (
                                                <Text size="small" type="tertiary">{depsText}</Text>
                                            ) : null}
                                        </li>
                                    );
                                })}
                            </ul>
                            {steps.length > PREVIEW_LIMIT ? (
                                <Button size="small" theme="borderless" onClick={onGoIntents}>
                                    {t('deepAssessments.graphPanel.briefViewAllIntents', null, "View all intents")}
                                </Button>
                            ) : null}
                        </>
                    ) : (
                        <Text type="tertiary" size="small">
                            {t('deepAssessments.graphPanel.briefEmptyIntents', null, "Planned exploration intents will appear here.")}
                        </Text>
                    )}
                </section>
                <section className="assessment-graph-brief-content">
                    <Text strong>{t('deepAssessments.graphPanel.briefSummaryTitle', null, "Stage summary")}</Text>
                    <Paragraph className="assessment-pre assessment-graph-summary">
                        {summary || t('deepAssessments.graphPanel.briefEmptySummary', null, "No stage summary saved yet.")}
                    </Paragraph>
                    {summary && task.updated_at ? (
                        <Text size="small" type="tertiary">
                            {t('deepAssessments.graphPanel.briefUpdatedAt', { time: formatDateTime(task.updated_at) }, "Assessment updated {{time}}")}
                        </Text>
                    ) : null}
                </section>
            </div>
        </details>
    );
}
