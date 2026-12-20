import { useState } from 'react';
import { Button, Input, Radio, RadioGroup, Switch, TextArea, Typography } from '@douyinfe/semi-ui';
import { IconChevronDown, IconChevronUp } from '@douyinfe/semi-icons';
import { Drawer, ErrorBanner } from '../../components/ui';
import { useT } from '../../lib/i18n';
import { buildPattern, describePattern } from './patterns';
import { ruleName, ruleMessage, validateRule } from './utils';
import TestPanel, { testMatch } from './TestPanel';

const { Text } = Typography;

export default function RuleEditor({ initial, adding, canWrite, onCancel, onApply }) {
    const t = useT();
    const { mode: originalMode, value, preset } = describePattern(initial.pattern);
    const [mode, setMode] = useState(adding ? 'keyword' : originalMode);
    const [values, setValues] = useState(adding ? {} : { [originalMode]: value });
    const [customRegex, setCustomRegex] = useState(!adding && originalMode === 'regex');
    const [changes, setChanges] = useState({});
    const [testing, setTesting] = useState(false);
    const [testDraft, setTestDraft] = useState({});
    const [checking, setChecking] = useState(false);
    const [error, setError] = useState(null);
    const disabled = !canWrite || checking;
    const content = values[mode] ?? '';
    const rule = { ...initial, ...changes, pattern: buildPattern(mode, content) };
    const validation = validateRule(rule, mode, t);
    const modes = preset ? ['preset', 'keyword', 'domain', 'regex'] : ['keyword', 'domain', 'regex'];

    const changeMode = next => {
        // Prefill the current expression when switching to regex, preserving the user's handwritten regex draft.
        if (next === 'regex' && !customRegex) setValues({ ...values, regex: rule.pattern });
        setMode(next);
        setError(null);
    };

    const patch = change => {
        setChanges({ ...changes, ...change });
        setError(null);
    };

    const apply = async () => {
        if (disabled) return;
        if (validation) {
            setError(new Error(validation));
            return;
        }
        // Custom RE2 patterns are validated by Go to avoid false rejections from JavaScript regex syntax.
        if (mode === 'regex' && rule.pattern !== initial.pattern) {
            setChecking(true);
            try {
                await testMatch({ rule, toolName: 'http_request', args: {}, t });
            } catch (requestError) {
                setError(requestError);
                return;
            } finally {
                setChecking(false);
            }
        }
        onApply(rule);
    };

    return (
        <Drawer visible title={t(adding ? 'toolGuard.addDialogTitle' : canWrite ? 'toolGuard.editTitle' : 'toolGuard.viewTitle')}
            onCancel={() => { if (!checking) onCancel(); }} onOk={canWrite ? apply : undefined}
            confirmLoading={checking} cancelButtonProps={{ disabled: checking }}
            okText={t(adding ? 'toolGuard.addToList' : 'toolGuard.updateList')}
            footer={canWrite ? undefined : <Button onClick={onCancel}>{t('common.close')}</Button>}>
            <div className="tool-guard-editor">
                <div className="tool-guard-editor-top">
                    <label className="tool-guard-field">
                        <Text strong>{t('toolGuard.ruleName')}</Text>
                        <Input value={changes.name ?? ruleName(t, initial)} maxLength={200} disabled={disabled} aria-label={t('toolGuard.ruleName')}
                            onChange={name => patch({ name })} placeholder={t('toolGuard.namePlaceholder')} />
                    </label>
                    <label className="tool-guard-field">
                        <Text strong>{t('toolGuard.ruleEnabled')}</Text>
                        <Switch checked={rule.enabled} disabled={disabled} aria-label={t('toolGuard.ruleEnabled')}
                            onChange={enabled => patch({ enabled })} />
                    </label>
                </div>
                {canWrite && <div className="tool-guard-field">
                    <Text strong>{t('toolGuard.matchType')}</Text>
                    <RadioGroup type="button" value={mode} aria-label={t('toolGuard.matchType')}
                        disabled={checking} onChange={event => changeMode(event.target.value)}>
                        {modes.map(key => <Radio key={key} value={key}>{t(`toolGuard.${key}`)}</Radio>)}
                    </RadioGroup>
                </div>}
                {mode === 'preset' ? (
                    <div className="tool-guard-preset">
                        <Text strong>{t('toolGuard.matchValue')}</Text>
                        <Text>{t(`toolGuard.${preset}`)}</Text>
                    </div>
                ) : (
                    <label className="tool-guard-field">
                        <Text strong>{t(mode === 'regex' ? 'toolGuard.pattern' : 'toolGuard.matchValue')}</Text>
                        {mode === 'regex' ? (
                            <TextArea value={content} rows={4} spellCheck={false} disabled={disabled}
                                aria-label={t('toolGuard.pattern')} className="tool-guard-mono"
                                onChange={regex => { setCustomRegex(true); setValues({ ...values, regex }); setError(null); }}
                                placeholder="^http_request$" />
                        ) : (
                            <Input value={content} disabled={disabled} aria-label={t('toolGuard.matchValue')}
                                onChange={text => { setValues({ ...values, [mode]: text }); setError(null); }}
                                placeholder={mode === 'domain' ? 'example.com' : t('toolGuard.keywordPlaceholder')} />
                        )}
                        <Text type="tertiary" size="small">{t(`toolGuard.${mode}Hint`)}</Text>
                    </label>
                )}
                {!canWrite && mode !== 'regex' && (
                    <details><summary>{t('toolGuard.pattern')}</summary><code>{rule.pattern}</code></details>
                )}
                <label className="tool-guard-field">
                    <Text strong>{t('toolGuard.message')}</Text>
                    <TextArea value={changes.message ?? ruleMessage(t, initial)} autosize={{ minRows: 2, maxRows: 5 }} disabled={disabled} aria-label={t('toolGuard.message')}
                        onChange={message => patch({ message })} placeholder={t('toolGuard.defaultPreview')} />
                    <Text type="tertiary" size="small">{t('toolGuard.messageHint')}</Text>
                </label>
                <div>
                    <Button type="tertiary" theme="borderless" aria-expanded={testing}
                        icon={testing ? <IconChevronUp /> : <IconChevronDown />} onClick={() => setTesting(!testing)}>
                        {t('toolGuard.singleTestTitle')}
                    </Button>
                    {testing && <TestPanel rule={rule} validation={validation} disabled={checking}
                        draft={testDraft} onChange={setTestDraft} />}
                </div>
                <ErrorBanner error={error} />
                {canWrite && <Text type="tertiary" size="small">{t('toolGuard.applyHint')}</Text>}
            </div>
        </Drawer>
    );
}
