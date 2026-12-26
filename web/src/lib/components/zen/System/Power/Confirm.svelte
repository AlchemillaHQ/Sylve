<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import {
		canManagePower,
		closePowerConfirm,
		powerActionIcon,
		powerBlockerText,
		powerConfirmCaption,
		powerConfirmSummary,
		powerDuration,
		powerGuestKey,
		powerGuestTypeLabel,
		powerPlanFromValue,
		powerPlanValue,
		powerReason,
		powerWarningTexts,
		usePowerPreflight
	} from '$lib/stores/power.svelte';
	import type { PowerAction } from '$lib/types/system/power';
	import { untrack } from 'svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import FooterButton from './FooterButton.svelte';
	import Pending from './Pending.svelte';
	import PoolMapping from '$lib/components/custom/System/Power/PoolMapping.svelte';

	let { node, action }: { node: string; action: PowerAction } = $props();

	const id = $props.id();
	const { check, reveal } = usePowerPreflight(
		untrack(() => node),
		untrack(() => action)
	);
	const kind = untrack(() => action);
	const preflight = $derived(check.preflight);
	const blockers = $derived(preflight?.blockers ?? []);
	const planned = $derived(check.withMaintenance && preflight?.maintenance === true);
	const blocked = $derived(
		!canManagePower(node)
			? 'You don’t have permission to power this node off'
			: !preflight || preflight.maintenance !== check.withMaintenance
				? 'Still checking the node'
				: !preflight.supported
					? powerReason(preflight.reason)
					: blockers.length
						? 'Wait for the items listed to finish'
						: check.migrationsPending
							? 'Each migration has to pass its check first'
							: ''
	);
	const title = $derived(
		kind === 'maintenance'
			? `Enter Maintenance on ${node}?`
			: kind === 'reboot'
				? `Reboot ${node}?`
				: `Shut Down ${node}?`
	);
	const confirmLabel = $derived(
		kind === 'maintenance' ? 'Enter Maintenance' : kind === 'reboot' ? 'Reboot' : 'Shut Down'
	);
	const blockedTitle = $derived(
		kind === 'maintenance'
			? 'Can’t Enter Maintenance Yet'
			: kind === 'reboot'
				? 'Can’t Reboot Yet'
				: 'Can’t Shut Down Yet'
	);
</script>

<Dialog.Root
	open={reveal.open}
	onOpenChange={(open) => {
		if (!open) closePowerConfirm();
	}}
>
	<Dialog.Content
		class="flex max-h-[min(44rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="{powerActionIcon(kind, true)} {kind === 'poweroff'
							? 'text-destructive'
							: 'text-zen-highlight-foreground'} size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">{title}</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					{powerConfirmSummary(kind, preflight, check.withMaintenance)}
				</Dialog.Description>
			</Dialog.Header>
			<Dialog.Close>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0">
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</Dialog.Close>
		</div>
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
		>
			<div class="space-y-4 p-4 text-sm">
				<p class="leading-relaxed text-pretty">
					{powerConfirmSummary(kind, preflight, check.withMaintenance)}
				</p>

				{#if kind !== 'maintenance' && preflight?.clustered}
					<div class="grid gap-2 sm:grid-cols-2">
						<Toggle
							id="{id}-maintenance"
							label="Enter Maintenance First"
							help="Protected guests move to other nodes instead of going down, and the cluster keeps new guests off this node until maintenance ends."
							checked={check.maintenance}
							disabled={check.starting}
							onChange={(value) => check.setMaintenance(value)}
						/>
						{#if kind === 'reboot' && check.maintenance}
							<Toggle
								id="{id}-exit"
								label="Leave Maintenance When It’s Back"
								help="Once the host is back and has rejoined the cluster, maintenance ends by itself and guests set to start at boot start. Turn this off to check the node first and end maintenance yourself."
								checked={check.exitAfterBoot}
								disabled={check.starting}
								onChange={(value) => (check.exitAfterBoot = value)}
							/>
						{/if}
					</div>
				{/if}

				{#if kind === 'maintenance'}
					<div class="grid gap-1.5">
						<Label for="{id}-reason"
							>Reason <span class="text-muted-foreground">(Optional)</span></Label
						>
						<Input
							id="{id}-reason"
							class="h-9"
							maxlength={512}
							placeholder="For example, replacing a disk"
							bind:value={check.reason}
							disabled={check.starting}
						/>
					</div>
				{/if}

				{#if !preflight}
					{#if check.error}
						<p class="flex items-center gap-2" role="alert">
							<span
								class="icon-[lucide--circle-alert] text-destructive size-4 shrink-0"
								aria-hidden="true"
							></span>
							<span class="text-destructive">{check.error}</span>
						</p>
					{:else}
						<Pending label="Checking guests and running tasks…" />
					{/if}
				{:else}
					{#if check.error}<p class="text-destructive" role="alert">{check.error}</p>{/if}
					{#if !preflight.supported}
						<p class="text-destructive" role="alert">{powerReason(preflight.reason)}</p>
					{:else if blockers.length}
						<div class="border-destructive/30 space-y-2 rounded-md border px-3 py-2.5" role="alert">
							<p class="text-destructive flex items-center gap-2 font-medium">
								<span class="icon-[lucide--octagon-alert] size-4 shrink-0" aria-hidden="true"
								></span>
								{blockedTitle}
							</p>
							<ul class="grid gap-1.5">
								{#each blockers as blocker, index (index)}
									<li class="flex gap-2">
										<span
											class="icon-[lucide--dot] text-muted-foreground mt-0.5 size-4 shrink-0"
											aria-hidden="true"
										></span>
										{powerBlockerText(blocker)}
									</li>
								{/each}
							</ul>
							<p class="text-muted-foreground text-xs">This list updates every few seconds.</p>
						</div>
					{/if}

					{#each powerWarningTexts(preflight, check.withMaintenance) as warning, index (index)}
						<p class="flex gap-2" role="status">
							<span
								class="icon-[lucide--triangle-alert] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
								aria-hidden="true"
							></span>
							{warning}
						</p>
					{/each}

					{#if preflight.guests.length}
						<div class="overflow-hidden rounded-md border">
							<ScrollArea
								fade
								scrollbarYClasses="hidden"
								viewportProps={{ class: 'max-h-72 overscroll-contain' }}
							>
								<table class="w-full text-left text-xs">
									<thead
										class="text-muted-foreground sticky top-0 z-10 [&_th]:bg-muted [&_th]:shadow-[inset_0_-1px_0_var(--border)]"
									>
										<tr>
											{#if !planned}<th class="w-12 px-3 py-2 font-medium">Step</th>{/if}
											<th class="px-3 py-2 font-medium">Guest</th>
											{#if planned}<th class="px-3 py-2 font-medium">Plan</th>{/if}
											<th class="px-3 py-2 font-medium whitespace-nowrap">Waits Up To</th>
											{#if !planned}
												<th class="hidden px-3 py-2 font-medium sm:table-cell">Starts at Boot</th>
											{/if}
										</tr>
									</thead>
									<tbody class="divide-y">
										{#each preflight.guests as guest (powerGuestKey(guest))}
											{@const choice = check.choice(guest)}
											{@const options = check.planOptions(guest)}
											<tr>
												{#if !planned}<td class="px-3 py-2 tabular-nums">{guest.step}</td>{/if}
												<td class="px-3 py-2">
													<span class="font-medium break-all">{guest.name || guest.guestId}</span>
													<span
														class="bg-muted text-muted-foreground ml-1.5 rounded px-1.5 text-[11px] leading-5 whitespace-nowrap"
														>{powerGuestTypeLabel(guest.guestType)} {guest.guestId}</span
													>
													{#if guest.policyId != null}
														<span
															class="icon-[lucide--shield-check] text-muted-foreground ml-1 inline-block size-3.5 align-[-2px]"
															title="Protected by replication"
															aria-label="Protected by replication"
														></span>
													{/if}
												</td>
												{#if planned}
													<td class="px-2 py-1.5">
														{#if options.length > 1}
															<Select.Root
																type="single"
																value={powerPlanValue(choice)}
																onValueChange={(value) =>
																	check.choose(guest, powerPlanFromValue(value))}
																disabled={check.starting}
															>
																<Select.Trigger
																	class="bg-background h-8 w-full min-w-44 text-xs dark:hover:bg-input/30"
																	aria-label="Plan for {guest.name || guest.guestId}"
																>
																	<span class="truncate">
																		{options.find(
																			(option) => option.value === powerPlanValue(choice)
																		)?.label ?? options[0].label}
																	</span>
																</Select.Trigger>
																<Select.Content class="z-60">
																	{#each options as option (option.value)}
																		<Select.Item value={option.value} label={option.label} />
																	{/each}
																</Select.Content>
															</Select.Root>
														{:else}
															<span
																class="px-1 {guest.note
																	? 'text-amber-700 dark:text-amber-400'
																	: ''}"
															>
																{options[0].label}
															</span>
														{/if}
														<PoolMapping {check} {guest} zen />
													</td>
												{/if}
												<td class="px-3 py-2 whitespace-nowrap">
													{choice.plan === 'stop' && guest.running
														? powerDuration(guest.timeoutSeconds)
														: '—'}
												</td>
												{#if !planned}
													<td class="text-muted-foreground hidden px-3 py-2 sm:table-cell">
														{guest.startAtBoot ? 'Yes' : 'No'}
													</td>
												{/if}
											</tr>
										{/each}
									</tbody>
								</table>
							</ScrollArea>
						</div>
						<p class="text-muted-foreground text-xs">{powerConfirmCaption(preflight)}</p>
					{/if}
				{/if}
			</div>
		</ScrollArea>
		<div class="flex shrink-0 justify-end gap-2 border-t p-4">
			<FooterButton
				label={confirmLabel}
				busyLabel="Starting…"
				busy={check.starting}
				{blocked}
				variant={kind === 'poweroff' ? 'destructive' : 'default'}
				onclick={() => void check.start()}
			/>
		</div>
	</Dialog.Content>
</Dialog.Root>
