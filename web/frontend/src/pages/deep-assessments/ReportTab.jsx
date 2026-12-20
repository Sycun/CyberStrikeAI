/** Report: Markdown preview, copy, and download. */
import { useState } from 'react';
import { Button, Empty, Space } from '@douyinfe/semi-ui';
import { api, downloadFile } from '../../lib/http';
import { useI18n } from '../../lib/i18n';
import { useResource } from '../../components/hooks';
import {
    SectionCard, ErrorBanner, MarkdownView, CopyButton, toastError, toastSuccess
} from '../../components/ui';

export default function ReportTab({ id, task, reloadToken }) {
    const { t, lang } = useI18n();
    const path = `/deep-assessments/${id}/report`;
    const [downloading, setDownloading] = useState(false);
    const resource = useResource(
        async () => ({ path, lang, markdown: await api.get(path, { lang }) }),
        [path, lang, reloadToken]
    );
    const report = resource.data;
    const content = report?.path === path && report.lang === lang && typeof report.markdown === 'string' ? report.markdown : '';
    const fileLabel = String(task?.name || id).replace(/[\\/:*?"<>|\s]+/g, '_').slice(0, 60) || id;

    const download = async () => {
        setDownloading(true);
        try {
            const name = await downloadFile(path, {
                query: { lang },
                filename: `assessment-${fileLabel}.md`
            });
            toastSuccess(t('deepAssessments.reportPage.downloaded', { name }, "Downloaded {{name}}"));
        } catch (error) {
            toastError(error, t('vulnerabilityPage.downloadFailed', null, "Download failed"));
        } finally {
            setDownloading(false);
        }
    };

    return (
        <div className="assessment-tab">
            <SectionCard
                title={t('deepAssessments.reportTitle', null, "Assessment report")}
                description={t('deepAssessments.coverage.reportDescription')}
                extra={(
                    <Space>
                        <CopyButton text={content} label={t('deepAssessments.reportPage.copyMarkdown', null, "Copy Markdown")} />
                        <Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, "Refresh")}</Button>
                        <Button size="small" theme="solid" type="primary" onClick={download} loading={downloading} disabled={!content}>
                            {t('deepAssessments.report', null, "Download report")}
                        </Button>
                    </Space>
                )}
            >
                <ErrorBanner error={resource.error} onRetry={() => resource.reload()} />
                {content ? (
                    <div className="assessment-report">
                        <MarkdownView content={content} />
                    </div>
                ) : (
                    !resource.loading ? <Empty title={t('deepAssessments.reportPage.emptyTitle', null, "Report is empty")} description={t('deepAssessments.reportPage.emptyDesc', null, "Start the assessment and save progress to generate a report.")} style={{ padding: 40 }} /> : null
                )}
            </SectionCard>
        </div>
    );
}
