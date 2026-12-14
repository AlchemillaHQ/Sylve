<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { mountTypeLabels } from '$lib/types/container/container';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import { editBlock, isRunning } from '../containers';
	import { getContainerPage } from './context';
	import SpecDialog from './SpecDialog.svelte';

	const page = getContainerPage();
	const { hostname, ocId } = page;

	let editing = $state(false);

	let container = $derived(page.container);
	let item = $derived(page.item);
	let live = $derived(page.live ?? undefined);
	let running = $derived(item ? isRunning(item) : false);
</script>

{#if container && item}
	<Panel title="Mounts" icon="icon-[lucide--hard-drive]" divided>
		{#snippet aside()}
			<EditButton
				blocked={editBlock(item, live, allowed('Guest.Config.Disk', `/container/${ocId}`))}
				onclick={() => (editing = true)}
			/>
		{/snippet}
		{#if container.mounts.length === 0}
			<p class="text-muted-foreground text-sm">
				No mounts. Data written in the container is lost when it’s recreated.
			</p>
		{:else}
			<div class="overflow-x-auto rounded-md border">
				<table class="w-full text-left text-sm">
					<thead class="bg-muted text-muted-foreground text-xs">
						<tr>
							<th class="px-3 py-2 font-medium">Path in Container</th>
							<th class="px-3 py-2 font-medium">Source</th>
							<th class="px-3 py-2 font-medium">Type</th>
							<th class="px-3 py-2 font-medium">Access</th>
						</tr>
					</thead>
					<tbody class="divide-y">
						{#each container.mounts as mount, index (index)}
							<tr>
								<td class="px-3 py-2 font-mono">{mount.target}</td>
								<td class="px-3 py-2">
									<span class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
										<span class="truncate font-mono" title={mount.source}>{mount.source}</span>
										{#if mount.type === 'volume'}
											<span
												class="text-muted-foreground truncate font-mono text-xs"
												title="{container.pool}/sylve/containers/{container.ocId}/{mount.source}"
											>
												{container.pool}/sylve/containers/{container.ocId}/{mount.source}
											</span>
										{/if}
									</span>
								</td>
								<td class="px-3 py-2 whitespace-nowrap">{mountTypeLabels[mount.type]}</td>
								<td class="text-muted-foreground px-3 py-2 whitespace-nowrap">
									{mount.readOnly ? 'Read-only' : 'Writable'}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</Panel>

	{#if editing}
		<SpecDialog
			{hostname}
			{container}
			section="storage"
			{running}
			onClose={() => (editing = false)}
			onSaved={() => void page.refresh()}
		/>
	{/if}
{:else}
	<Panel title="Mounts" icon="icon-[lucide--hard-drive]" divided>
		<div class="grid gap-2" role="status">
			<span class="sr-only">Loading the container</span>
			{#each [0, 1] as index (index)}
				<span class="bg-muted block h-8 w-full animate-pulse rounded-md" aria-hidden="true"></span>
			{/each}
		</div>
	</Panel>
{/if}
