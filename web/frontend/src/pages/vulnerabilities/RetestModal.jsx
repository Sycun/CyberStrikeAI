/** 复测漏洞：支持净室盲测复验、确定性报文复验（免模型）及完整历史分支复测。 */
import { useEffect, useId, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Banner, Form, Radio, RadioGroup, Space, Tag, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { Drawer, ErrorBanner, toastSuccess } from '../../components/ui';
import { queueRetestAutosend } from '../../lib/retest';

const { Text } = Typography;
const MAX_PROMPT = 20000;

function retestPromptDraft(vuln, t) {
    // 不传 vars，保留 {{vulnerability_id}} 等占位符由服务端在创建分支时解析。
    const base = t('vulnerabilityRetest.defaultPrompt', null,
        '请帮我对漏洞 {{vulnerability_id}} 进行验证，确认是否已修复。完成后更新该漏洞状态。');
    const guidance = String(vuln?.retest_notes || '').trim();
    if (!guidance) return base;
    return `${base}\n\n${t('vulnerabilityRetest.guidanceHeading', null, '验证方式（来自漏洞记录的复测方式）：')}\n${guidance}`;
}

export default function RetestModal({ visible, vuln, onClose }) {
    const t = useT();
    const navigate = useNavigate();
    const formId = useId();
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState(null);
    const [retestMode, setRetestMode] = useState('clean_room');
    const [deterministicResult, setDeterministicResult] = useState(null);

    useEffect(() => {
        setError(null);
        setDeterministicResult(null);
        setRetestMode('clean_room');
    }, [visible, vuln?.id]);

    const submit = async values => {
        if (saving || !vuln?.id) return;
        setSaving(true);
        setError(null);
        try {
            if (retestMode === 'deterministic') {
                const res = await api.post(`/vulnerabilities/${encodeURIComponent(vuln.id)}/verify-replay`, {
                    update_status: false
                });
                setDeterministicResult(res);
                const verdictLabel = t(`vulnerabilityPage.replayVerdict_${res?.verdict}`, null, res?.verdict || '');
                toastSuccess(t('vulnerabilityPage.verifyReplayDoneToast', { verdict: verdictLabel }, `确定性报文复验完成：${verdictLabel}`));
                return;
            }
            const result = await api.post(`/vulnerabilities/${encodeURIComponent(vuln.id)}/retest`, {
                mode: retestMode,
                prompt: String(values?.prompt || '').trim()
            });
            if (result?.deterministic_replay && !result?.conversation?.id) {
                setDeterministicResult(result.deterministic_replay);
                return;
            }
            // 服务端已解析占位符；交给聊天页在分支上自动发送。
            queueRetestAutosend(result.conversation.id, result.prompt);
            onClose?.();
            navigate(`/chat?conversation=${encodeURIComponent(result.conversation.id)}`);
        } catch (err) {
            setError(err);
        } finally {
            setSaving(false);
        }
    };

    const modeItems = [
        {
            value: 'clean_room',
            title: t('vulnerabilityRetest.modeCleanRoomTitle', null, '净室盲测复验（推荐）'),
            desc: t('vulnerabilityRetest.modeCleanRoom', null, '仅注入目标契约与原始证据，剥离历史推理偏见')
        },
        {
            value: 'deterministic',
            title: t('vulnerabilityRetest.modeDeterministicTitle', null, '确定性报文复验（免模型）'),
            desc: t('vulnerabilityRetest.modeDeterministic', null, '直接重放已绑定 HTTP 证据包并校验基线与探针断言')
        },
        {
            value: 'ai_branch',
            title: t('vulnerabilityRetest.modeAiBranchTitle', null, '完整历史分支复测'),
            desc: t('vulnerabilityRetest.modeAiBranch', null, '克隆原对话完整上下文，创建分支继续多轮交互验证')
        }
    ];

    return (
        <Drawer
            visible={visible}
            width={640}
            closable={!saving}
            closeOnEsc={!saving}
            onCancel={saving ? undefined : onClose}
            cancelButtonProps={{ disabled: saving }}
            title={t('vulnerabilityRetest.title', null, '复测漏洞')}
            formId={formId}
            okText={retestMode === 'deterministic'
                ? t('vulnerabilityPage.verifyReplayBtn', null, '确定性报文复验')
                : t('vulnerabilityRetest.confirm', null, '确认并开始复测')}
            confirmLoading={saving}
        >
            <div className="vulnerability-retest-head">
                <Text strong>{vuln?.title}</Text>
                <Text type="tertiary" size="small">
                    {t('vulnerabilityRetest.hint', null, '每次确认都会按所选引擎执行独立验证，不会覆盖原始漏洞发现上下文。')}
                </Text>
            </div>
            <div className="vulnerability-retest-modes">
                <Text strong size="small" className="vulnerability-retest-modes-label">
                    {t('vulnerabilityRetest.modeLabel', null, '复测方式')}
                </Text>
                <RadioGroup
                    value={retestMode}
                    onChange={e => setRetestMode(e.target.value)}
                    direction="vertical"
                    className="vulnerability-retest-radio-group"
                >
                    {modeItems.map(item => (
                        <label
                            key={item.value}
                            className={`vulnerability-retest-mode-card${retestMode === item.value ? ' is-active' : ''}`}
                        >
                            <Radio value={item.value}>
                                <span className="vulnerability-retest-mode-text">
                                    <span className="vulnerability-retest-mode-title">{item.title}</span>
                                    <span className="vulnerability-retest-mode-desc">{item.desc}</span>
                                </span>
                            </Radio>
                        </label>
                    ))}
                </RadioGroup>
            </div>
            {deterministicResult && (
                <div className="vulnerability-replay-verdict">
                    <Space spacing={8} wrap>
                        <Tag color={deterministicResult.verdict === 'reproduced' ? 'red' : deterministicResult.verdict === 'not_reproduced' ? 'green' : 'amber'}>
                            {t(`vulnerabilityPage.replayVerdict_${deterministicResult.verdict}`, null, deterministicResult.verdict)}
                        </Tag>
                        {deterministicResult.probe_status ? <Text size="small">{`HTTP ${deterministicResult.probe_status}`}</Text> : null}
                        {deterministicResult.duration_ms ? <Text type="tertiary" size="small">{`${deterministicResult.duration_ms} ms`}</Text> : null}
                    </Space>
                    {deterministicResult.summary ? <pre className="vulnerability-code vulnerability-replay-code">{deterministicResult.summary}</pre> : null}
                </div>
            )}
            <Form
                id={formId}
                key={`${visible}-${vuln?.id || ''}-${retestMode}`}
                onSubmit={submit}
                initValues={{ prompt: retestPromptDraft(vuln, t) }}
            >
                {retestMode === 'deterministic' ? (
                    <Banner
                        type="info"
                        bordered
                        closeIcon={null}
                        className="vulnerability-retest-banner"
                        description={t(
                            'vulnerabilityRetest.deterministicBanner',
                            null,
                            '将直接读取该漏洞已绑定的 HTTP 证据包（基线请求与触发探针），在服务端完成报文重放与确定性断言比对，无需填写提示词，不调用大模型。'
                        )}
                    />
                ) : (
                    <Form.TextArea
                        id={`${formId}-prompt`}
                        field="prompt"
                        rows={8}
                        maxCount={MAX_PROMPT}
                        autosize
                        label={t('vulnerabilityRetest.promptLabel', null, '复测提示词')}
                        extraText={t('vulnerabilityRetest.placeholderHint', null, '占位符发送时自动替换，也支持在后续对话中手动输入。')}
                        rules={[{
                            required: true,
                            whitespace: true,
                            message: t('vulnerabilityRetest.promptRequired', null, '请输入复测提示词。')
                        }]}
                    />
                )}
                <ErrorBanner error={error} />
            </Form>
        </Drawer>
    );
}
