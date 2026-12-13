<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createCluster, refreshClusterAfterLifecycleChange } from '$lib/api/cluster/cluster';
	import { Input } from '$lib/components/ui/input/index.js';
	import { normalizeNodeIP } from '$lib/utils/string';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { setupError } from './cluster';
	import { typing } from '../../typing.svelte';

	let { onClose, onDone }: { onClose: () => void; onDone: () => void } = $props();

	const id = $props.id();
	const fallback = 'The cluster couldn’t be created.';

	let ip = $state(normalizeNodeIP(window.location.hostname) ?? '');
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let issue = $derived(
		!ip.trim() ? 'Required' : normalizeNodeIP(ip) ? '' : 'Use an IPv4 or IPv6 address'
	);
	let problem = $derived(
		typing(`${id}-ip`) ? '' : attempted || (touched && issue !== 'Required') ? issue : ''
	);

	async function submit() {
		attempted = true;
		const address = normalizeNodeIP(ip);
		if (saving || issue || !address) return;
		saving = true;
		saveError = '';
		try {
			const response = await createCluster(address);
			if (closed) return;
			if (response.error) {
				saveError = setupError(response, fallback);
				onDone();
				return;
			}
			await refreshClusterAfterLifecycleChange();
			toast.success('Cluster created', { position: 'bottom-center' });
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Create a Cluster"
	icon="icon-[carbon--assembly-cluster]"
	description="Start a cluster with this node as its first member."
	action="Create Cluster"
	busy="Creating…"
	{saving}
	changed
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-ip"
		label="Node IP"
		help="The address other nodes reach this node on, IPv4 or IPv6 without a port. Cluster traffic uses ports 8180 and 8184."
		error={problem}
	>
		<Input
			id="{id}-ip"
			value={ip}
			placeholder="Like 10.0.0.10"
			class="font-mono"
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (ip = event.currentTarget.value)}
			onblur={() => (touched = true)}
			aria-invalid={problem ? true : undefined}
			aria-describedby={problem ? `${id}-ip-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
