import { languageArr, storage } from '$lib';
import { isDemoMode } from '$lib/demo/runtime';
import '../locales/main.loader.svelte.js';
import { loadLocale } from 'wuchale/load-utils';

export const ssr = false;
export const prerender = false;
export const csr = true;

let initialLocale: Promise<void> | undefined;

async function loadInitialLocale() {
	const stored = isDemoMode ? 'en' : storage.language;
	const locale = languageArr.find((entry) => entry.value === stored)?.value ?? 'en';
	try {
		await loadLocale(locale);
	} catch (error) {
		if (locale === 'en') throw error;
		await loadLocale('en');
	}
}

export const load = () =>
	(initialLocale ??= loadInitialLocale().catch((error) => {
		initialLocale = undefined;
		throw error;
	}));
