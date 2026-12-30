import os from 'node:os';
import { config as loadDotenv } from 'dotenv';
import { z } from 'zod';

loadDotenv({ quiet: true });

const logLevels = ['debug', 'info', 'warn', 'error'] as const;
export type LogLevel = typeof logLevels[number];

export interface WorkerConfig {
    controlPlane: {
        serverUrl: string;
        apiKey?: string;
        pool?: string;
    };
    browser: {
        type: 'chromium' | 'firefox' | 'webkit' | 'blood';
        headless: boolean;
        args: string[];
        blockPrivateNetworks: boolean;
    };
    gateway: {
        port: number;
        privateHostname: string;
        maxSlots: number;
    };
    lifecycle: {
        heartbeatIntervalMs: number;
        drainTimeoutMs: number;
    };
    logging: {
        level: LogLevel;
        format: 'json' | 'text';
    };
}

const sandboxFlags = new Set([
    'no-sandbox',
    'disable-setuid-sandbox',
    'disable-namespace-sandbox',
    'disable-seccomp-filter-sandbox',
    'disable-gpu-sandbox',
]);

const egressGuardFlags = new Set([
    'proxy-server',
    'proxy-pac-url',
    'proxy-bypass-list',
    'proxy-auto-detect',
    'no-proxy-server',
    'force-webrtc-ip-handling-policy',
]);

function flagName(arg: string): string {
    return arg.replace(/^-+/, '').split('=')[0]!;
}

const browserArgs = z.string().optional().transform((value, context) => {
    if (!value) {
        return [];
    }
    let parsed: unknown;
    try {
        parsed = JSON.parse(value);
    } catch {
        context.addIssue({ code: 'custom', message: 'BROWSER_ARGS must be a JSON array of strings' });
        return z.NEVER;
    }
    if (!Array.isArray(parsed) || !parsed.every(item => typeof item === 'string')) {
        context.addIssue({ code: 'custom', message: 'BROWSER_ARGS must be a JSON array of strings' });
        return z.NEVER;
    }
    const refused = parsed.filter(arg => sandboxFlags.has(flagName(arg)));
    if (refused.length > 0) {
        context.addIssue({
            code: 'custom',
            message: `BROWSER_ARGS must not turn off the browser sandbox: ${refused.join(', ')}`,
        });
        return z.NEVER;
    }
    return parsed;
});

const schema = z.object({
    SERVER_URL: z.url({ protocol: /^https?$/, message: 'SERVER_URL must be an http(s) URL' }),
    WORKER_API_KEY: z.string().transform(value => value || undefined).optional(),
    POOL: z.string()
        .regex(
            /^$|^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/,
            'POOL must be 1 to 63 lowercase letters, digits, and hyphens, and start and end with a letter or digit',
        )
        .transform(value => value || undefined)
        .optional(),
    BROWSER_TYPE: z.enum(['chromium', 'firefox', 'webkit', 'blood']).default('chromium'),
    PORT: z.coerce.number().int().min(1).max(65535).default(3131),
    PRIVATE_HOSTNAME: z.string().min(1).optional(),
    MAX_SLOTS: z.coerce.number().int().min(1).max(1024).default(5),
    HEADLESS: z.enum(['true', 'false']).default('true').transform(value => value === 'true'),
    BROWSER_ARGS: browserArgs,
    HEARTBEAT_INTERVAL: z.coerce.number().int().min(1).default(5),
    DRAIN_TIMEOUT: z.coerce.number().int().min(0).default(300),
    LOG_LEVEL: z.enum(logLevels).default('info'),
    LOG_FORMAT: z.enum(['json', 'text']).default('json'),
    BLOCK_PRIVATE_NETWORKS: z.enum(['true', 'false']).default('false').transform(value => value === 'true'),
}).superRefine((values, context) => {
    if (values.BROWSER_TYPE === 'blood') {
        if (!values.POOL || values.POOL === 'default') {
            context.addIssue({ code: 'custom', path: ['POOL'], message: 'Blood requires a non-default POOL' });
        }
        if (!values.HEADLESS) {
            context.addIssue({ code: 'custom', path: ['HEADLESS'], message: 'Blood requires HEADLESS=true' });
        }
        if (values.BROWSER_ARGS.length) {
            context.addIssue({ code: 'custom', path: ['BROWSER_ARGS'], message: 'Blood does not support BROWSER_ARGS' });
        }
    }
    if (!values.BLOCK_PRIVATE_NETWORKS) {
        return;
    }
    if (values.BROWSER_TYPE !== 'chromium') {
        context.addIssue({
            code: 'custom',
            message: 'BLOCK_PRIVATE_NETWORKS supports only BROWSER_TYPE=chromium',
            path: ['BLOCK_PRIVATE_NETWORKS'],
        });
    }
    const refused = values.BROWSER_ARGS.filter(arg => egressGuardFlags.has(flagName(arg)));
    if (refused.length > 0) {
        context.addIssue({
            code: 'custom',
            message: `BROWSER_ARGS must not change the proxy or WebRTC policy with BLOCK_PRIVATE_NETWORKS: ${refused.join(', ')}`,
            path: ['BROWSER_ARGS'],
        });
    }
});

let loadedConfig: WorkerConfig | null = null;

export function parseConfig(environment: NodeJS.ProcessEnv): WorkerConfig {
    const parsed = schema.parse(environment);
    return {
        controlPlane: {
            serverUrl: parsed.SERVER_URL,
            ...(parsed.WORKER_API_KEY && { apiKey: parsed.WORKER_API_KEY }),
            ...(parsed.POOL && { pool: parsed.POOL }),
        },
        browser: {
            type: parsed.BROWSER_TYPE,
            headless: parsed.HEADLESS,
            args: parsed.BROWSER_ARGS,
            blockPrivateNetworks: parsed.BLOCK_PRIVATE_NETWORKS,
        },
        gateway: {
            port: parsed.PORT,
            // A container hostname is its unique, routable container ID. This
            // lets Docker Compose scale workers without fixed hostnames.
            privateHostname: parsed.PRIVATE_HOSTNAME ?? os.hostname(),
            maxSlots: parsed.MAX_SLOTS,
        },
        lifecycle: {
            heartbeatIntervalMs: parsed.HEARTBEAT_INTERVAL * 1000,
            drainTimeoutMs: parsed.DRAIN_TIMEOUT * 1000,
        },
        logging: {
            level: parsed.LOG_LEVEL,
            format: parsed.LOG_FORMAT,
        },
    };
}

export function loadConfig(): WorkerConfig {
    if (loadedConfig) {
        return loadedConfig;
    }

    try {
        loadedConfig = parseConfig(process.env);
        return loadedConfig;
    } catch (error) {
        if (error instanceof z.ZodError) {
            console.error('Configuration validation failed:');
            for (const issue of error.issues) {
                console.error(`- ${issue.path.join('.') || 'environment'}: ${issue.message}`);
            }
            process.exit(1);
        }
        throw error;
    }
}
