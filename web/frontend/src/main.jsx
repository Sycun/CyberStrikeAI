import '@douyinfe/semi-ui/react19-adapter';
import { installDomMutationSafety } from './lib/dom-safety';
import { installChunkPreloadRecovery } from './lib/chunk-reload';

installDomMutationSafety();
installChunkPreloadRecovery();

import React from 'react';
import { createRoot } from 'react-dom/client';
import { HashRouter } from 'react-router-dom';
import { ConfigProvider } from '@douyinfe/semi-ui';
import zhCN from '@douyinfe/semi-ui/lib/es/locale/source/zh_CN';
import enUS from '@douyinfe/semi-ui/lib/es/locale/source/en_US';
import ruRU from '@douyinfe/semi-ui/lib/es/locale/source/ru_RU';
import arSA from '@douyinfe/semi-ui/lib/es/locale/source/ar';
import App from './App';
import { AuthProvider } from './lib/auth';
import { I18nProvider, useI18n } from './lib/i18n';
import { MotionProvider } from './lib/motion';
import { ThemeProvider } from './lib/theme';
import './styles/app.css';

const SEMI_LOCALES = { 'zh-CN': zhCN, 'en-US': enUS, 'ru-RU': ruRU, 'ar-SA': arSA };

function Shell() {
    const { lang } = useI18n();
    const rtl = lang === 'ar-SA';
    const content = (
        <MotionProvider>
            <AuthProvider>
                <HashRouter>
                    <App />
                </HashRouter>
            </AuthProvider>
        </MotionProvider>
    );
    // Semi wraps its children in a div only in RTL. Match that shape in LTR
    // so changing direction preserves the router, form drafts and filters.
    return (
        <ConfigProvider locale={SEMI_LOCALES[lang] || zhCN} direction={rtl ? 'rtl' : 'ltr'}>
            {rtl ? content : <div>{content}</div>}
        </ConfigProvider>
    );
}

createRoot(document.getElementById('root')).render(
    <React.StrictMode>
        <ThemeProvider>
            <I18nProvider>
                <Shell />
            </I18nProvider>
        </ThemeProvider>
    </React.StrictMode>
);
