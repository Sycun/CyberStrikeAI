/** Info collection provider config: default fields, field templates, and query examples (aligned with backend fofa.go). */
export const INFO_PROVIDERS = {
    fofa: {
        label: 'FOFA',
        maxSize: 10000,
        defaultFields: 'host,ip,port,domain,title,protocol,country,region,city,server',
        placeholder: { key: 'infoCollectPage.placeholders.fofa', fallback: 'app="Apache" && country="CN"' },
        fieldPresets: [
            { key: 'infoCollectPage.minFields', fallback: "Min fields", fields: 'host,ip,port,domain' },
            { key: 'infoCollectPage.webCommon', fallback: "Web common", fields: 'host,title,ip,port,domain,protocol,server,icp,country,region,city' },
            { key: 'infoCollectPage.intelEnhanced', fallback: "Intel enhanced", fields: 'host,ip,port,domain,title,protocol,country,region,city,server,asn,org,icp,header,banner' }
        ],
        queryPresets: [
            { key: 'infoCollectPage.presetApache', fallback: "Apache + China", query: { key: 'infoCollectPage.queryPresets.apacheCn', fallback: 'app="Apache" && country="CN"' } },
            { key: 'infoCollectPage.presetLogin', fallback: "Login page + China", query: { key: 'infoCollectPage.queryPresets.loginCn', fallback: "title=\"login\" && country=\"CN\"" } },
            { key: 'infoCollectPage.presetDomain', fallback: "By domain", query: { key: 'infoCollectPage.queryPresets.domain', fallback: 'domain="example.com"' } },
            { key: 'infoCollectPage.presetIp', fallback: "By IP", query: { key: 'infoCollectPage.queryPresets.ip', fallback: 'ip="1.1.1.1"' } }
        ],
        supportsFull: true
    },
    zoomeye: {
        label: 'ZoomEye',
        maxSize: 10000,
        defaultFields: 'ip,port,domain,hostname,title,service,app,country,city',
        placeholder: { key: 'infoCollectPage.placeholders.zoomeye', fallback: 'app="Apache" && country="CN"' },
        fieldPresets: [
            { key: 'infoCollectPage.minFields', fallback: "Min fields", fields: 'ip,port,domain,hostname' },
            { key: 'infoCollectPage.webCommon', fallback: "Web common", fields: 'ip,port,domain,hostname,title,service,app,country,city' },
            { key: 'infoCollectPage.intelEnhanced', fallback: "Intel enhanced", fields: 'ip,port,domain,hostname,title,service,app,country,city,org,isp,ssl' }
        ],
        queryPresets: [
            { key: 'infoCollectPage.presetApache', fallback: "Apache + China", query: { key: 'infoCollectPage.queryPresets.apacheCn', fallback: 'app="Apache" && country="CN"' } },
            { key: 'infoCollectPage.presetSsh', fallback: "SSH service", query: { key: 'infoCollectPage.queryPresets.ssh', fallback: 'service="ssh"' } },
            { key: 'infoCollectPage.presetDomain', fallback: "By domain", query: { key: 'infoCollectPage.queryPresets.domain', fallback: 'domain="example.com"' } },
            { key: 'infoCollectPage.presetIp', fallback: "By IP", query: { key: 'infoCollectPage.queryPresets.ip', fallback: 'ip="1.1.1.1"' } }
        ],
        supportsFull: false
    },
    quake: {
        label: 'Quake',
        maxSize: 10000,
        defaultFields: 'ip,port,domain,service.name,service.http.title,location.country_cn,location.province_cn,location.city_cn',
        placeholder: { key: 'infoCollectPage.placeholders.quake', fallback: "service.name:\"http\" AND country_cn:\"China\"" },
        fieldPresets: [
            { key: 'infoCollectPage.minFields', fallback: "Min fields", fields: 'ip,port,domain' },
            { key: 'infoCollectPage.webCommon', fallback: "Web common", fields: 'ip,port,domain,service.name,service.http.title,location.country_cn,location.city_cn' },
            { key: 'infoCollectPage.intelEnhanced', fallback: "Intel enhanced", fields: 'ip,port,domain,service.name,service.http.title,service.http.server,location.country_cn,location.province_cn,location.city_cn,asn' }
        ],
        queryPresets: [
            { key: 'infoCollectPage.presetHttpCn', fallback: "HTTP + China", query: { key: 'infoCollectPage.queryPresets.quakeHttp', fallback: "service.name:\"http\" AND country_cn:\"China\"" } },
            { key: 'infoCollectPage.presetPort443', fallback: "Port 443", query: { key: 'infoCollectPage.queryPresets.port443', fallback: 'port:443' } },
            { key: 'infoCollectPage.presetDomain', fallback: "By domain", query: { key: 'infoCollectPage.queryPresets.quakeDomain', fallback: 'domain:"example.com"' } },
            { key: 'infoCollectPage.presetIp', fallback: "By IP", query: { key: 'infoCollectPage.queryPresets.quakeIp', fallback: 'ip:"1.1.1.1"' } }
        ],
        supportsFull: true
    },
    shodan: {
        label: 'Shodan',
        maxSize: 1000,
        defaultFields: 'ip_str,port,hostnames,domains,org,isp,location.country_name,location.city,product,transport',
        placeholder: { key: 'infoCollectPage.placeholders.shodan', fallback: 'product:nginx country:CN' },
        fieldPresets: [
            { key: 'infoCollectPage.minFields', fallback: "Min fields", fields: 'ip_str,port,hostnames,domains' },
            { key: 'infoCollectPage.webCommon', fallback: "Web common", fields: 'ip_str,port,hostnames,domains,product,org,location.country_name,location.city' },
            { key: 'infoCollectPage.intelEnhanced', fallback: "Intel enhanced", fields: 'ip_str,port,hostnames,domains,org,isp,asn,location.country_name,location.city,product,transport,ssl.cert.subject.cn' }
        ],
        queryPresets: [
            { key: 'infoCollectPage.presetNginxCn', fallback: "Nginx + China", query: { key: 'infoCollectPage.queryPresets.nginxCn', fallback: 'product:nginx country:CN' } },
            { key: 'infoCollectPage.presetSsh', fallback: "SSH service", query: { key: 'infoCollectPage.queryPresets.port22', fallback: 'port:22' } },
            { key: 'infoCollectPage.presetCertDomain', fallback: "Certificate domain", query: { key: 'infoCollectPage.queryPresets.certDomain', fallback: 'ssl.cert.subject.cn:example.com' } },
            { key: 'infoCollectPage.presetAmazon443', fallback: 'Amazon 443', query: { key: 'infoCollectPage.queryPresets.amazon443', fallback: 'org:"Amazon" port:443' } }
        ],
        supportsFull: false
    }
};

export const PROVIDER_OPTIONS = Object.entries(INFO_PROVIDERS)
    .map(([value, config]) => ({ value, label: config.label }));

export function providerConfig(provider) {
    return INFO_PROVIDERS[provider] || INFO_PROVIDERS.fofa;
}

export function splitFields(raw) {
    return String(raw || '')
        .split(',')
        .map(field => field.trim())
        .filter(Boolean);
}

export function defaultVisibleFields(fields, limit = 5) {
    const preferred = ['host', 'ip', 'port', 'domain', 'title', 'protocol', 'server', 'country', 'city'];
    const picked = preferred.filter(field => fields.includes(field));
    const rest = fields.filter(field => !picked.includes(field));
    return [...picked, ...rest].slice(0, limit);
}

/** Infer the target address (host/domain/IP) from a result row. */
export function inferTarget(row, fields) {
    if (!row || typeof row !== 'object') return '';
    const pick = names => {
        for (const name of names) {
            const value = row[name];
            if (Array.isArray(value) && value.length) return String(value[0]);
            if (value) return String(value);
        }
        return '';
    };
    const host = pick(['host', 'url', 'hostname']);
    if (host) return host;
    const domain = pick(['domain', 'domains', 'hostnames']);
    if (domain) return domain;
    const ip = pick(['ip', 'ip_str']);
    const port = row.port;
    if (ip) return port ? `${ip}:${port}` : ip;
    return '';
}

export function rowsForIndexes(results, indexes) {
    const set = new Set(indexes.map(Number));
    return (results || []).filter((_, index) => set.has(index));
}

export const FOFA_RESULT_FIELD_LIMIT = 5;
