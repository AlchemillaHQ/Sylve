<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { listGrants, listRoles } from '$lib/api/auth/permissions';
	import { joinCluster, refreshClusterAfterLifecycleChange } from '$lib/api/cluster/cluster';
	import { Input } from '$lib/components/ui/input/index.js';
	import { isAPIResponse } from '$lib/utils/http';
	import { getClusterJoinErrorMessage } from '$lib/utils/cluster';
	import { nodeIPFamily, normalizeNodeIP } from '$lib/utils/string';
	import { onDestroy, onMount } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { errorDetail } from './cluster';
	import { typing } from '../../typing.svelte';

	let { onClose, onDone }: { onClose: () => void; onDone: () => void } = $props();

	type Field = 'ip' | 'leaderIp' | 'key';

	const id = $props.id();

	let draft = $state({
		ip: normalizeNodeIP(window.location.hostname) ?? '',
		leaderIp: '',
		key: ''
	});
	let replaced = $state.raw<string[]>([]);
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	onMount(() => {
		void Promise.all([listGrants(), listRoles()]).then(([grants, roles]) => {
			if (closed) return;
			replaced = [
				...(isAPIResponse(grants) ? [] : grants).map(
					(grant) => `${grant.role} on ${grant.path} for ${grant.subject}`
				),
				...(isAPIResponse(roles) ? [] : roles)
					.filter((role) => !role.builtin)
					.map((role) => `Custom role ${role.name}`)
			];
		});
	});

	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		const ip = normalizeNodeIP(draft.ip);
		const leader = normalizeNodeIP(draft.leaderIp);
		if (!draft.ip.trim()) found.ip = 'Required';
		else if (!ip) found.ip = 'Use an IPv4 or IPv6 address';
		if (!draft.leaderIp.trim()) found.leaderIp = 'Required';
		else if (!leader) found.leaderIp = 'Use an IPv4 or IPv6 address';
		else if (ip && nodeIPFamily(ip) !== nodeIPFamily(leader)) {
			found.leaderIp = `Use an IPv${nodeIPFamily(ip)} address`;
		}
		if (!draft.key.trim()) found.key = 'Required';
		return found;
	});

	function problem(field: Field): string {
		if (typing(`${id}-${field}`)) return '';
		const issue = issues[field] ?? '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function described(field: Field): string | undefined {
		return problem(field) ? `${id}-${field}-error` : undefined;
	}

	async function submit() {
		attempted = true;
		const ip = normalizeNodeIP(draft.ip);
		const leader = normalizeNodeIP(draft.leaderIp);
		if (saving || Object.keys(issues).length > 0 || !ip || !leader) return;
		if (!storage.nodeId) {
			saveError = 'This node has no ID yet. Reload the page and try again.';
			return;
		}
		saving = true;
		saveError = '';
		try {
			const response = await joinCluster(storage.nodeId, ip, leader, draft.key.trim());
			if (closed) return;
			if (response.error) {
				saveError = getClusterJoinErrorMessage(
					`${response.message ?? ''} ${errorDetail(response)}`,
					false
				);
				onDone();
				return;
			}
			await refreshClusterAfterLifecycleChange();
			toast.success('Join started. Sylve keeps checking the cluster state in the background.', {
				position: 'bottom-center'
			});
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = 'This node couldn’t join the cluster.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet text(field: Field, placeholder: string)}
	<Input
		id="{id}-{field}"
		value={draft[field]}
		{placeholder}
		class="font-mono"
		autocomplete="off"
		spellcheck={false}
		disabled={saving}
		oninput={(event) => (draft[field] = event.currentTarget.value)}
		onblur={() => touched.add(field)}
		aria-invalid={problem(field) ? true : undefined}
		aria-describedby={described(field)}
	/>
{/snippet}

<EditDialog
	title="Join a Cluster"
	icon="icon-[lucide--log-in]"
	description="Add this node to an existing cluster with a join key."
	size="sm:max-w-xl"
	action="Join Cluster"
	busy="Joining…"
	{saving}
	changed
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-ip"
			label="Node IP"
			help="The address the cluster reaches this node on, IPv4 or IPv6 without a port. Cluster traffic uses ports 8180 and 8184."
			error={problem('ip')}
		>
			{@render text('ip', 'Like 10.0.0.11')}
		</FieldBlock>
		<FieldBlock
			id="{id}-leaderIp"
			label="Cluster Node IP"
			help="The address shown with the join key, of the cluster node that generated it."
			error={problem('leaderIp')}
		>
			{@render text('leaderIp', 'Like 10.0.0.10')}
		</FieldBlock>
	</div>
	<FieldBlock
		id="{id}-key"
		label="Join Key"
		help="Generate it on a cluster node with Add Node. A key admits one node; a new key replaces the old one."
		error={problem('key')}
	>
		<Input
			id="{id}-key"
			type="password"
			value={draft.key}
			placeholder="Paste the Join Key"
			class="font-mono"
			autocomplete="new-password"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (draft.key = event.currentTarget.value)}
			onblur={() => touched.add('key')}
			aria-invalid={problem('key') ? true : undefined}
			aria-describedby={described('key')}
		/>
	</FieldBlock>
	{#if replaced.length > 0}
		<div class="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm">
			<p class="font-medium">The cluster’s permissions replace this node’s</p>
			<p class="text-muted-foreground mt-0.5 text-xs">
				These are removed; root and admin keep full access.
			</p>
			<ul class="text-muted-foreground mt-2 max-h-32 space-y-0.5 overflow-y-auto text-xs">
				{#each replaced as line (line)}
					<li class="break-words">{line}</li>
				{/each}
			</ul>
		</div>
	{/if}
</EditDialog>
