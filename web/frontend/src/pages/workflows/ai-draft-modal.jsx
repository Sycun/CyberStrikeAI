/** Modal for generating an executable penetration-testing workflow draft from natural language. */
import { useEffect, useState } from 'react';
import { Banner, Button, Checkbox, Space, Tag, TextArea, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useAuth } from '../../lib/auth';
import { useT } from '../../lib/i18n';
import { Drawer, toastError, toastWarning } from '../../components/ui';
import RecordGraph from '../graph/RecordGraph';
import { errText } from './helpers';

const { Text } = Typography;

const PROGRESS_STEPS = ['understand', 'match', 'draft', 'audit'];

let cachedTools = null;

async function fetchAvailableTools(canReadTools) {
    if (!canReadTools) return [];
    if (cachedTools) return cachedTools;
    const collected = [];
    const seen = new Set();
    let page = 1;
    let totalPages = 1;
    try {
        while (page <= totalPages && page <= 20) {
            const data = await api.get('/config/tools', { page, page_size: 100 });
            totalPages = Number(data?.total_pages) || 1;
            for (const tool of data?.tools || []) {
                if (!tool?.name) continue;
                const key = tool.is_external && tool.external_mcp ? `${tool.external_mcp}::${tool.name}` : tool.name;
                if (seen.has(key)) continue;
                seen.add(key);
                collected.push({ key, name: tool.name, enabled: tool.enabled !== false });
            }
            page += 1;
        }
        cachedTools = collected;
    } catch (error) {
        return collected;
    }
    return collected;
}

export default function WorkflowAiModal({ visible, onCancel, onApply }) {
    const t = useT();
    const { hasPermission } = useAuth();
    const canReadTools = hasPermission('mcp:read') || hasPermission('config:read');

    const [prompt, setPrompt] = useState('');
    const [includeObjective, setIncludeObjective] = useState(true);
    const [allowSchedule, setAllowSchedule] = useState(false);
    const [allowHighRisk, setAllowHighRisk] = useState(false);
    const [allowFallback, setAllowFallback] = useState(true);
    const [generating, setGenerating] = useState(false);
    const [activeStep, setActiveStep] = useState('');
    const [result, setResult] = useState(null);

    useEffect(() => {
        if (!visible) {
            setGenerating(false);
            setActiveStep('');
        }
    }, [visible]);

    const examples = [
        {
            key: 'domainMonitor',
            label: t('workflows.ai.exampleDomain', null, "Domain monitor"),
            text: t('workflows.ai.examples.domainMonitor', null, "Continuously monitor a domain's subdomains, certificates, and exposed pages, then generate a report when new assets appear")
        },
        {
            key: 'pentestChain',
            label: t('workflows.ai.examplePentest', null, "Pentest workflow"),
            text: t('workflows.ai.examples.pentestChain', null, "Run subdomain discovery, port scanning, directory discovery and vulnerability scanning on the target assets; submit high-risk findings for human approval and output a penetration test report")
        },
        {
            key: 'reportReview',
            label: t('workflows.ai.exampleReport', null, "Report approval"),
            text: t('workflows.ai.examples.reportReview', null, "Collect threat intelligence every day, generate a report, and send it to the security owner for approval")
        },
        {
            key: 'assetTriage',
            label: t('workflows.ai.exampleTriage', null, "Asset triage"),
            text: t('workflows.ai.examples.assetTriage', null, "Extract high-risk assets from scan results, deduplicate them, and output remediation suggestions")
        }
    ];

    const generate = async () => {
        const text = prompt.trim();
        if (!text) {
            toastWarning(t('workflows.ai.promptRequired', null, "Describe the workflow request first."));
            return;
        }
        setGenerating(true);
        setResult(null);
        setActiveStep('understand');
        try {
            setActiveStep('match');
            const availableTools = await fetchAvailableTools(canReadTools);
            setActiveStep('draft');
            const response = await api.post('/workflows/generate-draft', {
                prompt: text,
                options: {
                    include_objective: Boolean(includeObjective),
                    allow_schedule: Boolean(allowSchedule),
                    allow_high_risk: Boolean(allowHighRisk),
                    allow_fallback: Boolean(allowFallback)
                },
                available_tools: availableTools
            }, { timeout: 100000 });
            setActiveStep('audit');
            const draft = response?.result || response;
            if (!draft?.graph) {
                throw new Error(t('workflows.ai.generateFailed', null, "Generation failed"));
            }
            setResult(draft);
            setActiveStep('done');
            if (Array.isArray(draft.audit?.validation) && draft.audit.validation.length > 0) {
                toastWarning(t('workflows.ai.generatedWithIssues', null, "The draft still has validation issues. Adjust the request and try again."));
            }
        } catch (error) {
            setActiveStep('');
            toastError(errText(error, t('workflows.ai.generateFailed', null, "Generation failed")));
        } finally {
            setGenerating(false);
        }
    };

    const validationErrors = result?.audit?.validation || [];
    const savable = Boolean(result?.graph) && result?.audit?.savable !== false && validationErrors.length === 0;
    const nodes = result?.graph?.nodes || [];
    const edges = result?.graph?.edges || [];
    const capabilities = (result?.capabilities || []).map(cap => {
        if (!cap) return '';
        if (cap.tool_name) return `${cap.label} → ${cap.tool_name}`;
        if (Array.isArray(cap.tool_candidates) && cap.tool_candidates.length) {
            const label = cap.label || '';
            const candidates = cap.tool_candidates.join(', ');
            return t('workflows.ai.toolCandidates', { label, candidates }, "{{label}} (candidates: {{candidates}})");
        }
        return cap.label || '';
    }).filter(Boolean);
    const missingFields = result?.audit?.missing_fields || [];
    const assumptions = result?.audit?.assumptions || [];
    const riskWarnings = result?.audit?.risk_warnings || [];
    const highRisk = Boolean(result?.audit?.high_risk || riskWarnings.length);
    const generatorLabel = result?.generator === 'llm'
        ? t('workflows.ai.generatorLLM', null, "Model generated")
        : (result?.fallback_reason
            ? t('workflows.ai.generatorFallback', null, "Deterministic fallback")
            : t('workflows.ai.generatorServer', null, "Server draft generator"));

    return (
        <Drawer
            visible={visible}
            title={t('workflows.ai.title', null, "Create Workflow from Natural Language")}
            onCancel={onCancel}
            width={780}
            footer={(
                <Space>
                    <Button onClick={onCancel}>{t('common.cancel', null, "Cancel")}</Button>
                    <Button
                        disabled={!savable || generating}
                        onClick={() => result && onApply?.(result)}
                    >
                        {t('workflows.ai.apply', null, "Render to canvas")}
                    </Button>
                    <Button type="primary" loading={generating} onClick={generate}>
                        {generating ? t('workflows.ai.generating', null, "Generating…") : t('workflows.ai.generate', null, "Generate draft")}
                    </Button>
                </Space>
            )}
        >
            <div className="workflow-ai-stack">
                <Text type="tertiary" size="small">
                    {t('workflows.ai.subtitle', null, "AI generates an editable draft and will not save or run it automatically.")}
                </Text>

                <div className="workflow-form-field">
                    <Text strong size="small">{t('workflows.ai.promptLabel', null, "Workflow request")}</Text>
                    <TextArea
                        aria-label={t('workflows.ai.promptLabel', null, "Workflow request")}
                        rows={4}
                        value={prompt}
                        disabled={generating}
                        placeholder={t('workflows.ai.promptPlaceholder', null, "Example: continuously monitor a domain's subdomains, certificates, and exposed pages, then generate a report when new assets appear")}
                        onChange={setPrompt}
                    />
                </div>

                <Space wrap>
                    <Text type="tertiary" size="small">{t('workflows.ai.examplesLabel', null, "Example requests")}:</Text>
                    {examples.map(item => (
                        <Button key={item.key} size="small" disabled={generating} onClick={() => setPrompt(item.text)}>
                            {item.label}
                        </Button>
                    ))}
                </Space>

                <div className="workflow-ai-options">
                    <Checkbox checked={includeObjective} disabled={generating} onChange={e => setIncludeObjective(e.target.checked)}>
                        {t('workflows.ai.includeObjective', null, "Generate objective configuration too")}
                    </Checkbox>
                    <Checkbox checked={allowSchedule} disabled={generating} onChange={e => setAllowSchedule(e.target.checked)}>
                        {t('workflows.ai.allowSchedule', null, "Allow scheduled trigger suggestions")}
                    </Checkbox>
                    <Checkbox checked={allowHighRisk} disabled={generating} onChange={e => setAllowHighRisk(e.target.checked)}>
                        {t('workflows.ai.allowHighRisk', null, "Allow high-risk node drafts")}
                    </Checkbox>
                    <Checkbox checked={allowFallback} disabled={generating} onChange={e => setAllowFallback(e.target.checked)}>
                        {t('workflows.ai.allowFallback', null, "Allow deterministic fallback if AI fails")}
                    </Checkbox>
                </div>

                {activeStep ? (
                    <Space wrap>
                        {PROGRESS_STEPS.map((step, index) => {
                            const activeIdx = PROGRESS_STEPS.indexOf(activeStep);
                            const done = activeStep === 'done' || (activeIdx >= 0 && index < activeIdx);
                            const current = activeStep === step;
                            return (
                                <Tag key={step} size="small" color={done ? 'green' : (current ? 'blue' : 'grey')}>
                                    {done ? '✓ ' : `${index + 1}. `}
                                    {t(`workflows.ai.steps.${step}`, null, step)}
                                </Tag>
                            );
                        })}
                    </Space>
                ) : null}

                {result ? (
                    <div className="workflow-ai-result-box">
                        {result.fallback_reason ? (
                            <Banner
                                type="warning"
                                bordered
                                closeIcon={null}
                                description={t('workflows.ai.serverFallbackNotice', { reason: result.fallback_reason }, "Model generation is unavailable: {{reason}}")}
                            />
                        ) : null}

                        <Space wrap>
                            <Tag size="small" color="blue">{generatorLabel}</Tag>
                            <Tag size="small" color="cyan">
                                {t('workflows.ai.resultNodes', null, "Nodes")}: {result.stats?.nodes ?? nodes.length}
                            </Tag>
                            <Tag size="small" color="cyan">
                                {t('workflows.ai.resultEdges', null, "Edges")}: {result.stats?.edges ?? edges.length}
                            </Tag>
                            <Tag size="small" color={highRisk ? 'orange' : 'green'}>
                                {t('workflows.ai.resultRisk', null, "Risk")}: {highRisk ? t('workflows.ai.riskHigh', null, "High") : t('workflows.ai.riskLow', null, "Low")}
                            </Tag>
                            <Tag size="small" color={savable ? 'green' : 'red'}>
                                {t('workflows.ai.resultSaveState', null, "Savable")}: {savable ? t('workflows.ai.yes', null, "Yes") : t('workflows.ai.no', null, "No")}
                            </Tag>
                        </Space>

                        {nodes.length > 0 ? <RecordGraph nodes={nodes} edges={edges} /> : null}

                        {capabilities.length > 0 ? (
                            <div className="workflow-ai-section">
                                <Text strong size="small">{t('workflows.ai.capabilityTrace', null, "Capability toolchain")}</Text>
                                <ul className="workflow-link-list">
                                    {capabilities.map((item, idx) => <li key={idx}>{item}</li>)}
                                </ul>
                            </div>
                        ) : null}

                        {missingFields.length > 0 ? (
                            <div className="workflow-ai-section">
                                <Text strong size="small" type="warning">{t('workflows.ai.missingFields', null, "Missing configuration")}</Text>
                                <ul className="workflow-link-list">
                                    {missingFields.map((item, idx) => <li key={idx}>{item}</li>)}
                                </ul>
                            </div>
                        ) : null}

                        {assumptions.length > 0 ? (
                            <div className="workflow-ai-section">
                                <Text strong size="small">{t('workflows.ai.assumptions', null, "Assumptions")}</Text>
                                <ul className="workflow-link-list">
                                    {assumptions.map((item, idx) => <li key={idx}>{item}</li>)}
                                </ul>
                            </div>
                        ) : null}

                        {riskWarnings.length > 0 ? (
                            <Banner
                                type="warning"
                                bordered
                                closeIcon={null}
                                description={riskWarnings.join('; ')}
                            />
                        ) : null}

                        {validationErrors.length > 0 ? (
                            <Banner
                                type="danger"
                                bordered
                                closeIcon={null}
                                description={validationErrors.join('; ')}
                            />
                        ) : null}
                    </div>
                ) : null}
            </div>
        </Drawer>
    );
}
