/** 报告：Markdown 预览、复制与下载。 */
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
            toastSuccess(t('deepAssessments.reportPage.downloaded', { name }, `已下载 ${name}`));
        } catch (error) {
            toastError(error, t('vulnerabilityPage.downloadFailed', null, '下载失败'));
        } finally {
            setDownloading(false);
        }
    };

    return (
        <div className="assessment-tab">
            <SectionCard
                title={t('deepAssessments.reportTitle', null, '测评报告')}
                description={t('deepAssessments.coverage.reportDescription')}
                extra={(
                    <Space>
                        <CopyButton text={content} label={t('deepAssessments.reportPage.copyMarkdown', null, '复制 Markdown')} />
                        <Button size="small" onClick={() => resource.reload()} loading={resource.loading}>{t('deepAssessments.refresh', null, '刷新')}</Button>
                        <Button size="small" theme="solid" type="primary" onClick={download} loading={downloading} disabled={!content}>
                            {t('deepAssessments.report', null, '下载报告')}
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
                    !resource.loading ? <Empty title={t('deepAssessments.reportPage.emptyTitle', null, '报告为空')} description={t('deepAssessments.reportPage.emptyDesc', null, '开始测评并保存进展后可生成报告。')} style={{ padding: 40 }} /> : null
                )}
            </SectionCard>
        </div>
    );
}
