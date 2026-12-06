/* The Recipe Box — Smart Shopping List & Optional Shopper Sidecar */
window.RecipeBoxGroceries = {
        // --- Grocery List ---
        async fetchGroceries(silent = false) {
            if (!silent) this.isLoadingGroceries = true;
            try {
                const res = await fetch('/api/groceries');
                if (res.ok) {
                    this.groceryItems = await res.json();
                }
            } catch (err) {
                console.error('Error fetching groceries:', err);
            } finally {
                this.isLoadingGroceries = false;
            }
        },

        get activeGroceries() {
            return this.groceryItems.filter(i => !i.is_pantry_staple);
        },

        get pantryStaples() {
            return this.groceryItems.filter(i => i.is_pantry_staple);
        },

        get groupedAisles() {
            const groups = {};
            for (const item of this.activeGroceries) {
                const aisle = item.aisle || 'Other';
                if (!groups[aisle]) groups[aisle] = [];
                groups[aisle].push(item);
            }
            for (const aisle of Object.keys(groups)) {
                groups[aisle].sort((a, b) => Number(Boolean(a.checked)) - Number(Boolean(b.checked)));
            }
            return groups;
        },

        get checkedCount() {
            return this.groceryItems.filter(i => i.checked).length;
        },

        async toggleGroceryItem(item) {
            // Optimistic UI update
            item.checked = item.checked ? 0 : 1;
            try {
                await fetch(`/api/groceries/${item.id}/toggle`, { method: 'POST' });
            } catch (err) {
                this.fetchGroceries(true);
            }
        },

        async addCustomGrocery() {
            if (!this.newGroceryName.trim()) return;
            const name = this.newGroceryName.trim();
            const aisle = this.newGroceryAisle;
            this.newGroceryName = '';
            try {
                const res = await fetch('/api/groceries', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ name, aisle })
                });
                if (res.ok) {
                    this.fetchGroceries(true);
                }
            } catch (err) {
                this.showToast('Failed to add item');
            }
        },

        async deleteGrocery(item, event) {
            if (event) event.stopPropagation();
            try {
                await fetch(`/api/groceries/${item.id}`, { method: 'DELETE' });
                this.fetchGroceries(true);
            } catch (err) {
                this.showToast('Failed to delete item');
            }
        },

        async rationalizeGroceries() {
            this.isAiOptimizingGroceries = true;
            if (this._rationalizeTimeout) clearTimeout(this._rationalizeTimeout);
            this._rationalizeTimeout = setTimeout(() => {
                this.isAiOptimizingGroceries = false;
                this.fetchGroceries(true);
            }, 180000);

            try {
                const res = await fetch('/api/groceries/rationalize', { method: 'POST' });
                if (res.ok) {
                    this.showToast('✨ Merging and organising your list...');
                } else {
                    if (this._rationalizeTimeout) clearTimeout(this._rationalizeTimeout);
                    this.isAiOptimizingGroceries = false;
                    this.showToast('Could not optimize grocery list');
                }
            } catch (err) {
                if (this._rationalizeTimeout) clearTimeout(this._rationalizeTimeout);
                this.isAiOptimizingGroceries = false;
                this.showToast(`Error: ${err.message}`);
            }
        },


        async clearCheckedGroceries() {

            try {
                await fetch('/api/groceries/clear-checked', { method: 'POST' });
                this.showToast('Checked items cleared');
                this.fetchGroceries(true);
            } catch (err) {
                this.showToast('Failed to clear items');
            }
        },

        async clearAllGroceries() {
            if (!confirm('Clear entire grocery list?')) return;
            try {
                await fetch('/api/groceries/clear-all', { method: 'POST' });
                this.fetchGroceries(true);
            } catch (err) {
                this.showToast('Failed to clear list');
            }
        },

        async copyGroceryList() {
            const active = this.activeGroceries.filter(i => !i.checked);
            if (active.length === 0) {
                this.showToast('No unchecked items to copy');
                return;
            }
            const groups = {};
            for (const item of active) {
                const aisle = item.aisle || 'Other';
                if (!groups[aisle]) groups[aisle] = [];
                let nameStr = item.name;
                if (!nameStr.match(/^\d/)) {
                    const qtyStr = (item.quantity ? item.quantity + ' ' + (item.unit ? item.unit + ' ' : '') : '');
                    nameStr = qtyStr + nameStr;
                }
                groups[aisle].push(nameStr);
            }

            let text = '🛒 Grocery List:\n';
            for (const [aisle, items] of Object.entries(groups)) {
                text += `\n*${aisle}*\n`;
                for (const it of items) {
                    text += `• ${it}\n`;
                }
            }

            try {
                if (navigator.clipboard && navigator.clipboard.writeText) {
                    await navigator.clipboard.writeText(text.trim());
                    this.showToast('📋 Copied grocery list to clipboard!');
                } else {
                    const textarea = document.createElement('textarea');
                    textarea.value = text.trim();
                    document.body.appendChild(textarea);
                    textarea.select();
                    document.execCommand('copy');
                    document.body.removeChild(textarea);
                    this.showToast('📋 Copied grocery list to clipboard!');
                }
            } catch (e) {
                this.showToast('Could not copy to clipboard');
            }
        },

        // ================= WAITROSE SHOPPER INTEGRATION =================
        get shopperReviewItems() {
            return (this.shopperJob?.items || []).filter(i => i.status === 'needs_review');
        },

        get shopperProcessedItems() {
            return (this.shopperJob?.items || []).filter(i => i.status !== 'needs_review');
        },

        saveShopperUrl() {
            const cleaned = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            if (!cleaned) return;
            this.shopperUrl = cleaned;
            localStorage.setItem('shopper_api_url', cleaned);
            this.showToast('Saved shopper endpoint URL');
        },

        openShopperModal() {
            this.shopperModalOpen = true;
            this.fetchShopperOrderContext();
        },

        closeShopperModal() {
            this.shopperModalOpen = false;
        },

        async fetchShopperOrderContext() {
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const res = await fetch(`${base}/api/waitrose/order-context`);
                if (res.ok) this.shopperOrderContext = await res.json();
            } catch (e) {}
        },

        dismissAmendOrderNotice(orderId) {
            this.dismissedAmendOrderId = String(orderId || '');
            localStorage.setItem('shopper_dismissed_amend_order_id', this.dismissedAmendOrderId);
        },

        _stopShopperStreams() {
            if (this._shopperEventSource) {
                this._shopperEventSource.close();
                this._shopperEventSource = null;
            }
            if (this._shopperPollTimer) {
                clearInterval(this._shopperPollTimer);
                this._shopperPollTimer = null;
            }
        },

        async sendToWaitrose() {
            const unchecked = this.activeGroceries.filter(i => !i.checked);
            if (unchecked.length === 0) {
                this.showToast('No unchecked items to send');
                return;
            }
            this.shopperModalOpen = true;
            this.shopperJob = null;
            this.shopperAwaitingChoice = false;
            this.shopperPendingItems = unchecked;
            this._shopperCheckedIds = new Set();
            this._stopShopperStreams();

            this.shopperLoadingContext = true;
            await this.fetchShopperOrderContext();
            this.shopperLoadingContext = false;

            const ctx = this.shopperOrderContext;
            if (ctx && ctx.amendable_order && ctx.amendable_order.order_id) {
                this.shopperTargetChoice = ctx.default_target === 'amendable' ? 'amendable' : 'new_trolley';
                this.shopperAwaitingChoice = true;
                return;
            }

            await this._submitShopperList(unchecked, ctx?.default_order_id || null);
        },

        cancelShopperChoice() {
            this.shopperAwaitingChoice = false;
            this.shopperPendingItems = [];
            this.shopperModalOpen = false;
        },

        async confirmShopperTarget() {
            const items = this.shopperPendingItems && this.shopperPendingItems.length > 0
                ? this.shopperPendingItems
                : this.activeGroceries.filter(i => !i.checked);
            const ctx = this.shopperOrderContext;
            let targetOrderId = null;
            if (this.shopperTargetChoice === 'amendable' && ctx?.amendable_order?.order_id) {
                targetOrderId = ctx.amendable_order.order_id;
            } else if (this.shopperTargetChoice === 'new_trolley') {
                targetOrderId = ctx?.pending_order_id || (ctx?.amending_order ? null : ctx?.order_id) || null;
            }
            this.shopperAwaitingChoice = false;
            await this._submitShopperList(items, targetOrderId);
        },

        async _submitShopperList(unchecked, targetOrderId) {
            this.isSendingToShopper = true;
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const payload = {
                    list_id: `chef-${this.weekStart || 'list'}`,
                    source: 'gemini-chef',
                    skip_pantry_staples: !this.showPantryStaples,
                    items: unchecked,
                };
                if (targetOrderId) {
                    payload.target_order_id = String(targetOrderId);
                }
                const res = await fetch(`${base}/api/shopping-lists`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify(payload),
                });
                if (!res.ok) {
                    throw new Error(`HTTP ${res.status}`);
                }
                const accepted = await res.json();
                this.showToast('Sent shopping list to Waitrose shopper');
                this.subscribeShopperJob(accepted.job_id);
            } catch (err) {
                console.error('Failed to send to shopper:', err);
                this.shopperShowSettings = true;
                this.showToast(`Could not reach shopper (${err.message})`);
            } finally {
                this.isSendingToShopper = false;
            }
        },

        async _syncCheckedGroceriesFromShopper(job) {
            if (!job || !Array.isArray(job.items)) return;
            for (const item of job.items) {
                if (item.status !== 'auto_added' && item.status !== 'resolved') continue;
                if (!item.source_item_id) continue;
                const key = String(item.source_item_id);
                if (this._shopperCheckedIds.has(key)) continue;
                const match = this.groceryItems.find(g => String(g.id) === key);
                if (match && !match.checked) {
                    this._shopperCheckedIds.add(key);
                    await this.toggleGroceryItem(match);
                }
            }
        },

        subscribeShopperJob(jobId) {
            this._stopShopperStreams();
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');

            const applyJob = (job) => {
                this.shopperJob = job;
                this._syncCheckedGroceriesFromShopper(job);
            };

            const refresh = async () => {
                try {
                    const r = await fetch(`${base}/api/jobs/${jobId}`);
                    if (r.ok) {
                        const job = await r.json();
                        applyJob(job);
                        if (['needs_review', 'completed', 'failed'].includes(job.status)) {
                            if (this._shopperPollTimer) {
                                clearInterval(this._shopperPollTimer);
                                this._shopperPollTimer = null;
                            }
                        }
                    }
                } catch (e) {}
            };

            refresh();
            this._shopperPollTimer = setInterval(refresh, 1500);

            try {
                this._shopperEventSource = new EventSource(`${base}/api/jobs/${jobId}/events`);
                for (const ev of ['snapshot', 'job_needs_review', 'job_completed']) {
                    this._shopperEventSource.addEventListener(ev, (e) => {
                        applyJob(JSON.parse(e.data));
                    });
                }
                this._shopperEventSource.addEventListener('item_updated', () => refresh());
            } catch (e) {}
        },

        async resolveShopperItem(itemId, action, productId, quantity, remember) {
            if (!this.shopperJob) return;
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const res = await fetch(`${base}/api/jobs/${this.shopperJob.job_id}/resolve`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({
                        resolutions: [{ item_id: itemId, action, product_id: productId, quantity, remember }],
                    }),
                });
                if (!res.ok) throw new Error(`HTTP ${res.status}`);
                this.shopperJob = await res.json();
                await this._syncCheckedGroceriesFromShopper(this.shopperJob);
                this.showToast(action === 'skip' ? 'Skipped item' : 'Added to Waitrose trolley');
            } catch (err) {
                console.error('Failed to resolve item:', err);
                this.showToast(`Failed to update item (${err.message})`);
            }
        },

        async syncWaitroseHistory() {
            this.isSyncingShopperHistory = true;
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const res = await fetch(`${base}/api/history/sync?limit=30`, { method: 'POST' });
                if (!res.ok) throw new Error(`HTTP ${res.status}`);
                const data = await res.json();
                this.showToast(`Synced ${data.orders_fetched} orders (${data.unique_products} products)`);
            } catch (err) {
                this.showToast(`History sync failed (${err.message})`);
            } finally {
                this.isSyncingShopperHistory = false;
            }
        },

        async confirmWaitroseAmendment() {
            const oid = this.shopperOrderContext?.order_id;
            if (!oid) return;
            if (!window.confirm(`Confirm and place amendment for Waitrose order #${oid}?`)) {
                return;
            }
            this.isPlacingWaitroseOrder = true;
            const base = (this.shopperUrl || '').trim().replace(/\/+$/, '');
            try {
                const res = await fetch(`${base}/api/waitrose/orders/${encodeURIComponent(oid)}/place`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ confirm: true, paper_statement: false, delivery_note: '' }),
                });
                if (!res.ok) {
                    const errBody = await res.json().catch(() => ({}));
                    throw new Error(errBody.detail || `HTTP ${res.status}`);
                }
                this.showToast(`Confirmed amendment for Waitrose order #${oid}`);
                await this.fetchShopperOrderContext();
            } catch (err) {
                this.showToast(`Could not confirm amendment (${err.message})`);
            } finally {
                this.isPlacingWaitroseOrder = false;
            }
        }
};
