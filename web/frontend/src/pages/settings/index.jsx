/**
 * System settings: tabbed sections; each section fetches its own data and handles its own errors independently.
 * Deep link #/settings?section=token-usage (consistent with the legacy page).
 */
import { useMemo } from 'react';
import { useOutletContext, useSearchParams } from 'react-router-dom';
import { Tabs } from '@douyinfe/semi-ui';
import { PageHeader } from '../../components/ui';
import { useT } from '../../lib/i18n';
import RobotAlerts from '../../components/RobotAlerts';
import BasicSection from './sections/BasicSection';
import ModelsSection from './sections/ModelsSection';
import OperationsSection from './sections/OperationsSection';
import BackupSection from './sections/BackupSection';
import WebSearchSection from './sections/WebSearchSection';
import KnowledgeSection from './sections/KnowledgeSection';
import TokenUsageSection from './sections/TokenUsageSection';
import StorageSection from './sections/StorageSection';
import UpdateSection from './sections/UpdateSection';
import AuditSection from './sections/AuditSection';
import AppearanceSection from './sections/AppearanceSection';
import './page.css';

const SECTION_KEYS = ['basic', 'models', 'web-search', 'operations', 'backup', 'knowledge', 'token-usage', 'storage', 'update', 'audit', 'alerts', 'appearance'];

export default function SettingsPage() {
    const t = useT();
    const { mobile } = useOutletContext();
    const [params, setParams] = useSearchParams();

    const requested = params.get('section');
    const activeKey = useMemo(
        () => (SECTION_KEYS.includes(requested) ? requested : 'basic'),
        [requested]
    );

    const change = key => {
        const next = new URLSearchParams(params);
        next.set('section', key);
        next.delete('focus');
        setParams(next, { replace: true });
    };

    return (
        <div className="settings-page">
            <PageHeader
                title={t('settings.title', null, "System settings")}
                description={t('settings.pageDesc', null, "Manage configuration, models, usage, storage, audit logs and appearance. Each section loads independently.")}
            />
            <Tabs
                type="line"
                tabPosition={mobile ? 'top' : 'left'}
                collapsible={mobile}
                lazyRender
                activeKey={activeKey}
                onChange={change}
                className="settings-tabs"
            >
                <Tabs.TabPane itemKey="basic" tab={t('settings.nav.basic', null, "Basic")}>
                    <BasicSection active={activeKey === 'basic'} />
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="models" tab={t('settings.nav.models', null, "Models and tools")}>
                    <ModelsSection />
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="web-search" tab={t('settings.nav.webSearch', null, "Web search")}>
                    <WebSearchSection />
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="operations" tab={t('settings.nav.operations', null, "Global Capabilities")}><OperationsSection /></Tabs.TabPane>
                <Tabs.TabPane itemKey="backup" tab={t('settings.nav.backup', null, "Backup & Migration")}><BackupSection /></Tabs.TabPane>
                <Tabs.TabPane itemKey="knowledge" tab={t('settings.nav.knowledge', null, "Knowledge base")}>
                    <KnowledgeSection />
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="token-usage" tab={t('settings.nav.tokenUsage', null, "Token usage")}>
                    <TokenUsageSection />
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="storage" tab={t('settings.nav.storage', null, "Storage cleanup")}>
                    <StorageSection />
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="update" tab={t('settings.nav.update', null, "One-Click Update")}>
                    <UpdateSection />
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="audit" tab={t('settings.nav.audit', null, "Audit logs")}>
                    <AuditSection />
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="alerts" tab={t('vulnerabilityPage.alertTitle')}>
                    {activeKey === 'alerts' && <RobotAlerts />}
                </Tabs.TabPane>
                <Tabs.TabPane itemKey="appearance" tab={t('settings.nav.appearance', null, "Appearance")}>
                    <AppearanceSection />
                </Tabs.TabPane>
            </Tabs>
        </div>
    );
}
