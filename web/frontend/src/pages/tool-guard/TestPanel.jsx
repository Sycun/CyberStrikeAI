/** Test matching only calls the server dry-run endpoint and does not execute tools. */
import { useState } from 'react';
import { Banner, Button, Input, Radio, RadioGroup, TextArea, Typography } from '@douyinfe/semi-ui';
import { api } from '../../lib/http';
import { useT } from '../../lib/i18n';
import { Drawer, ErrorBanner } from '../../components/ui';
import { describePattern } from './patterns';
import { requestConfig, ruleName, ruleMessage, singleRuleConfig } from './utils';

const { Text } = Typography;
const DEFAULT_TOOL = 'http_request';

export async function testMatch({ config, rule, toolName, args, t }) {
    const response = await api.post('/tool-guard/test', {
        config: rule ? singleRuleConfig(rule) : requestConfig(config),
        toolName, arguments: args
    });
    if (typeof response?.blocked !== 'boolean') {
        throw new Error(t('toolGuard.invalidTestResponse'));
    }
    return response;
}

function example(rule) {
    if (!rule) return 'https://example.gov.cn';
    const { mode, value, preset } = describePattern(rule.pattern);
    if (preset === 'government') return 'https://example.gov.cn';
    if (preset === 'education') return 'https://example.edu.cn';
    if (preset === 'deletePaths') return 'https://example.org/items/delete';
    if (mode === 'domain') return `https://${value}`;
    return mode === 'keyword' ? value : '';
}

// When the drawer is closed, only the input is kept. Reopening must re-validate with the latest rules.
export function TestDrawer({ visible, onCancel, config }) {
    const t = useT();
    const [draft, setDraft] = useState({});
    return (
        <Drawer visible={visible} title={t('toolGuard.testAll')} onCancel={onCancel}>
            {visible && <TestPanel config={config} draft={draft} onChange={setDraft} />}
        </Drawer>
    );
}

export default function TestPanel({ config, rule, validation, disabled, draft, onChange }) {
    const t = useT();
    const { format = 'plain', text = example(rule), toolName = DEFAULT_TOOL, argsText } = draft;
    const patch = change => onChange({ ...draft, ...change });
    const [busy, setBusy] = useState(false);
    const [outcome, setOutcome] = useState(null);
    const plain = format === 'plain';
    const json = argsText ?? JSON.stringify({ url: text }, null, 2);
    // The draft may have changed by the time the test-match response returns; the result must correspond to the current input.
    const snapshot = JSON.stringify([rule, format, plain ? text : [toolName, json], validation]);
    const { result, error } = outcome?.snapshot === snapshot ? outcome : {};
    const match = result?.match;
    const matchedRule = match && (rule || config.rules.find(item => item.id === match.ruleId));
    const message = matchedRule && matchedRule.message.replaceAll('{match}', () => match.matchedText) === match.message
        ? ruleMessage(t, matchedRule).replaceAll('{match}', () => match.matchedText) : match?.message;
    const off = !rule && !config.enabled;

    const run = async () => {
        if (disabled || busy) return;
        setOutcome(null);
        setBusy(true);
        try {
            if (validation) throw new Error(validation);
            let args;
            if (plain) {
                if (!text.trim()) throw new Error(t('toolGuard.textRequired'));
                args = { url: text };
            } else {
                if (!toolName.trim()) throw new Error(t('toolGuard.toolRequired'));
                try {
                    args = JSON.parse(json);
                    if (!args || Array.isArray(args) || typeof args !== 'object') throw new Error();
                } catch {
                    throw new Error(t('toolGuard.invalidArguments'));
                }
            }
            const response = await testMatch({ config, rule, toolName: plain ? DEFAULT_TOOL : toolName.trim(), args, t });
            setOutcome({ snapshot, result: response });
        } catch (requestError) {
            setOutcome({ snapshot, error: requestError });
        } finally {
            setBusy(false);
        }
    };

    return (
        <div className="tool-guard-test">
            <Text type="tertiary" size="small">{t(rule ? 'toolGuard.testSingleHint' : 'toolGuard.testAllHint')}</Text>
            {off && !result && <Banner type="info" closeIcon={null} description={t('toolGuard.disabledResult')} />}
            <RadioGroup type="button" buttonSize="small" value={format} aria-label={t('toolGuard.test')}
                onChange={event => patch({ format: event.target.value })}>
                <Radio value="plain">{t('toolGuard.plainTest')}</Radio>
                <Radio value="json">{t('toolGuard.jsonTest')}</Radio>
            </RadioGroup>
            {plain ? (
                <label className="tool-guard-field">
                    <Input value={text} onChange={value => patch({ text: value })} aria-label={t('toolGuard.plainTest')}
                        placeholder={t('toolGuard.plainPlaceholder')} onEnterPress={run} />
                    <Text type="tertiary" size="small">{t('toolGuard.plainHint')}</Text>
                </label>
            ) : (
                <>
                    <label className="tool-guard-field">
                        <Text strong>{t('toolGuard.testTool')}</Text>
                        <Input value={toolName} onChange={value => patch({ toolName: value })} aria-label={t('toolGuard.testTool')} />
                    </label>
                    <label className="tool-guard-field">
                        <Text strong>{t('toolGuard.testArguments')}</Text>
                        <TextArea value={json} onChange={value => patch({ argsText: value })} rows={4} spellCheck={false}
                            aria-label={t('toolGuard.testArguments')} className="tool-guard-mono" />
                    </label>
                </>
            )}
            <Button theme="solid" loading={busy} disabled={disabled} onClick={run} className="tool-guard-test-run">
                {t(busy ? 'toolGuard.testing' : 'toolGuard.test')}
            </Button>
            <ErrorBanner error={error} />
            {outcome && !result && !error && <Text type="tertiary" size="small">{t('toolGuard.testChanged')}</Text>}
            {result && (
                <div className="tool-guard-test-result" role="status">
                    {off ? <Text>{t('toolGuard.disabledResult')}</Text> : (
                        <Text strong type={result.blocked ? 'warning' : 'success'}>
                            {rule ? t(result.blocked ? 'toolGuard.singleMatched' : 'toolGuard.singleNotMatched')
                                : t(result.blocked ? 'toolGuard.blocked' : 'toolGuard.notBlocked')}
                        </Text>
                    )}
                    {result.blocked && match && (
                        <dl>
                            <dt>{t('toolGuard.matchedRule')}</dt><dd>{ruleName(t, { id: match.ruleId, name: match.ruleName }) || match.ruleId}</dd>
                            <dt>{t('toolGuard.matchedText')}</dt><dd><code>{match.matchedText}</code></dd>
                            <dt>{t('toolGuard.matchedMessage')}</dt><dd>{message}</dd>
                        </dl>
                    )}
                </div>
            )}
        </div>
    );
}
