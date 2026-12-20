import { useEffect, useRef, useState } from 'react';
import { Button, TextArea, Typography } from '@douyinfe/semi-ui';
import { Drawer, ErrorBanner } from '../../components/ui';
import { api } from '../../lib/http';
import { formatDateTime } from '../../lib/format';
import { useT } from '../../lib/i18n';

export default function ProgressQuestions({ id }) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState('');
    const [turns, setTurns] = useState([]);
    const [pending, setPending] = useState(false);
    const [error, setError] = useState(null);
    const request = useRef(null);
    const latest = useRef(null);

    useEffect(() => () => request.current?.abort(), []);
    useEffect(() => {
        if (open && turns.length) latest.current?.scrollIntoView({ block: 'nearest' });
    }, [open, turns]);

    const ask = async () => {
        const question = draft.trim();
        if (!question || request.current) return;
        const controller = new AbortController();
        request.current = controller;
        setPending(true);
        setError(null);
        try {
            const history = turns.slice(-3).map(turn => ({
                question: turn.question.slice(0, 600), answer: turn.answer.slice(0, 1000)
            }));
            const data = await api.post(`/deep-assessments/${encodeURIComponent(id)}/question`,
                { question, history }, { signal: controller.signal, timeout: 95000 });
            setTurns(previous => [...previous, { question, answer: data.answer, updated: data.updated_at }]);
            setDraft('');
        } catch (failure) {
            if (!controller.signal.aborted) setError(failure);
        } finally {
            request.current = null;
            setPending(false);
        }
    };

    return (
        <>
            <Button onClick={() => setOpen(true)}>{t('deepAssessments.progressQuestions.title', null, "Assessment Q&A")}</Button>
            <Drawer visible={open} title={t('deepAssessments.progressQuestions.title', null, "Assessment Q&A")} onCancel={() => setOpen(false)} width={540}
                footer={(
                    <form className="assessment-question-form" onSubmit={event => {
                        event.preventDefault();
                        event.currentTarget.elements.namedItem('question')?.focus();
                        ask();
                    }}>
                        <TextArea name="question" aria-label={t('deepAssessments.progressQuestions.askAria', null, "Ask about assessment progress")} placeholder={t('deepAssessments.progressQuestions.placeholder', null, "What is being done now? Which directions are waiting to be handled?")}
                            rows={3} maxLength={2000} value={draft} onChange={setDraft} readOnly={pending} />
                        <Button htmlType="submit" theme="solid" loading={pending} disabled={pending || !draft.trim()}>{t('chat.send', null, "Send")}</Button>
                    </form>
                )}
            >
                <Typography.Paragraph type="tertiary">{t('deepAssessments.progressQuestions.hint', null, "Read-only Q&A. The model answers based on the assessment records at the time of the question; the conversation is cleared after leaving this assessment page.")}</Typography.Paragraph>
                <div role="log" aria-label={t('deepAssessments.progressQuestions.logAria', null, "Q&A log")} aria-live="polite">
                    {turns.map((turn, index) => (
                        <section className="assessment-question-turn" key={index} ref={index === turns.length - 1 ? latest : undefined}>
                            <Typography.Text strong>{t('deepAssessments.progressQuestions.you', null, "You")}</Typography.Text>
                            <p>{turn.question}</p>
                            <Typography.Text strong>{t('deepAssessments.progressQuestions.model', null, "Model")}</Typography.Text>
                            <p>{turn.answer}</p>
                            <Typography.Text size="small" type="tertiary">{t('deepAssessments.progressQuestions.updatedAt', { time: formatDateTime(turn.updated) }, "Task updated at {{time}}")}</Typography.Text>
                        </section>
                    ))}
                    {pending ? <Typography.Text type="tertiary">{t('deepAssessments.progressQuestions.pending', null, "Loading progress and generating an answer…")}</Typography.Text> : null}
                </div>
                <ErrorBanner error={error} onRetry={ask} />
            </Drawer>
        </>
    );
}
