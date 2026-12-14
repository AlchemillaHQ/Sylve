<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import type { AccessSeeds } from '$lib/components/zen/Datacenter/Permissions/data.svelte';
	import Guest from '$lib/components/zen/Datacenter/Permissions/Guest.svelte';
	import { getContainerPage } from './context';

	let { cached }: { cached: AccessSeeds } = $props();

	const page = getContainerPage();
</script>

<Guest {cached} path="/container/{page.ocId}" noun="container" host={page} />
