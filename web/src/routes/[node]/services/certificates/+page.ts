import { getCertificates } from '$lib/api/services/certificates';
import { getDynamicDNSEntries } from '$lib/api/services/dynamic-dns';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ params }) => {
	const hostname = params.node;
	if (ui.zen) return { zen: true as const, hostname };
	const [certificateResult, dynamicDNSResult] = await Promise.all([
		cachedFetch(
			'certificates',
			async () => await getCertificates(hostname),
			SEVEN_DAYS,
			false,
			hostname
		),
		cachedFetch(
			'dynamic-dns-entries',
			async () => await getDynamicDNSEntries(hostname, undefined, true),
			SEVEN_DAYS,
			false,
			hostname
		)
	]);

	return {
		zen: false as const,
		hostname,
		certificates: Array.isArray(certificateResult) ? certificateResult : [],
		dynamicDNSEntries: Array.isArray(dynamicDNSResult) ? dynamicDNSResult : []
	};
};
