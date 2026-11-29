<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Command from '$lib/components/ui/command/index.js';
	import * as Popover from '$lib/components/ui/popover/index.js';

	type Choice = { name: string; size: string; reason: string };

	let {
		choices,
		loading = false,
		failed = false,
		disabled = false,
		onRetry,
		onAdd
	}: {
		choices: Choice[];
		loading?: boolean;
		failed?: boolean;
		disabled?: boolean;
		onRetry: () => void;
		onAdd: (name: string) => void;
	} = $props();

	let open = $state(false);
</script>

<Popover.Root bind:open>
	<Popover.Trigger {disabled}>
		{#snippet child({ props })}
			<Button {...props} type="button" variant="outline" class="h-9 gap-2">
				<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>Add Volume
			</Button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content class="z-60 w-80 p-0" align="end" sideOffset={4}>
		{#if failed}
			<div class="flex flex-col items-center gap-3 p-4 text-center text-sm">
				<p class="text-muted-foreground">Volumes couldn’t be loaded.</p>
				<Button variant="outline" size="sm" onclick={onRetry}>Try Again</Button>
			</div>
		{:else if loading}
			<p class="text-muted-foreground flex items-center justify-center gap-2 p-4 text-sm">
				<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
				Loading volumes…
			</p>
		{:else}
			<Command.Root>
				<Command.Input placeholder="Search volumes…" />
				<Command.List class="max-h-72">
					<Command.Empty>No matching volumes.</Command.Empty>
					{#each choices as choice (choice.name)}
						<Command.Item
							value={choice.name}
							disabled={Boolean(choice.reason)}
							onSelect={() => {
								onAdd(choice.name);
								open = false;
							}}
						>
							<span
								class="icon-[carbon--volume-block-storage] text-muted-foreground size-4 shrink-0"
								aria-hidden="true"
							></span>
							<span class="min-w-0 flex-1">
								<span class="block truncate">{choice.name}</span>
								<span class="text-muted-foreground block truncate text-xs">
									{choice.reason || choice.size}
								</span>
							</span>
						</Command.Item>
					{/each}
				</Command.List>
			</Command.Root>
		{/if}
	</Popover.Content>
</Popover.Root>
