/* The Recipe Box — Weekly Meal Planner */
window.RecipeBoxPlanner = {
        // --- Meal Planner ---
        calculateWeekDays() {
            const today = new Date();
            const dayOfWeek = today.getDay(); // 0 = Sunday, 1 = Monday, ...
            const mondayOffset = dayOfWeek === 0 ? -6 : 1 - dayOfWeek;
            
            const startOfWeek = new Date(today);
            startOfWeek.setDate(today.getDate() + mondayOffset + (this.weekOffset * 7));

            const days = [];
            const todayIso = this.formatLocalDate(today);

            for (let i = 0; i < 7; i++) {
                const d = new Date(startOfWeek);
                d.setDate(startOfWeek.getDate() + i);
                const isoStr = this.formatLocalDate(d);
                const dayName = d.toLocaleDateString('en-US', { weekday: 'short' });
                const monthDay = d.toLocaleDateString('en-US', { month: 'short', day: 'numeric' });
                const isToday = isoStr === todayIso;

                days.push({
                    iso: isoStr,
                    dayName,
                    monthDay,
                    isToday
                });
            }
            this.weekDays = days;
        },


        changeWeek(delta) {
            this.weekOffset += delta;
            this.calculateWeekDays();
            this.fetchPlan();
        },

        resetToCurrentWeek() {
            this.weekOffset = 0;
            this.calculateWeekDays();
            this.fetchPlan();
        },

        async fetchPlan(silent = false) {
            if (!silent) this.isLoadingPlan = true;
            try {
                const start = this.weekDays[0].iso;
                const end = this.weekDays[6].iso;
                const res = await fetch(`/api/plan?start_date=${start}&end_date=${end}`);
                if (res.ok) {
                    this.planEntries = await res.json();
                }
            } catch (err) {
                console.error('Error fetching plan:', err);
            } finally {
                this.isLoadingPlan = false;
            }
        },

        getEntriesForDaySlot(dateStr, slot) {
            return this.planEntries.filter(p => p.date === dateStr && p.slot === slot);
        },

        openAddMealModal(dateStr, slot = 'dinner', preselectedRecipe = null) {
            this.planTargetDate = dateStr;
            this.planTargetSlot = slot;
            this.planSearchQuery = '';
            this.planCustomTitle = '';
            this.planServings = preselectedRecipe ? (this.parseYieldToNumber(preselectedRecipe.recipe_yield) || 2) : 2;
            this.planModalOpen = true;
        },

        async scheduleRecipe(recipe, customServings = null) {
            try {
                const serv = customServings || this.planServings || (recipe ? this.parseYieldToNumber(recipe.recipe_yield) : 2) || 2;
                const res = await fetch('/api/plan', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({
                        date: this.planTargetDate,
                        slot: this.planTargetSlot,
                        recipe_id: recipe ? recipe.id : null,
                        custom_title: recipe ? null : this.planCustomTitle.trim(),
                        servings: serv
                    })
                });
                if (res.ok) {
                    this.showToast('Meal scheduled');
                    this.planModalOpen = false;
                    this.fetchPlan();
                }
            } catch (err) {
                this.showToast('Failed to schedule meal');
            }
        },

        async updateEntryServings(entry, newServings) {
            if (!entry) return;
            const target = Math.max(1, Math.min(99, parseInt(newServings) || 1));
            if (target === entry.servings) return;
            const oldServings = entry.servings || 2;
            entry.servings = target;
            try {
                const res = await fetch(`/api/plan/${entry.id}`, {
                    method: 'PATCH',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ servings: target })
                });
                if (!res.ok) {
                    entry.servings = oldServings;
                    this.showToast('Failed to update servings');
                }
            } catch (err) {
                entry.servings = oldServings;
                this.showToast('Failed to update servings');
            }
        },

        async deleteMealEntry(entryId, event) {
            if (event) event.stopPropagation();
            try {
                const res = await fetch(`/api/plan/${entryId}`, { method: 'DELETE' });
                if (res.ok) {
                    this.showToast('Meal removed');
                    this.fetchPlan();
                }
            } catch (err) {
                this.showToast('Failed to remove meal');
            }
        },

        async generateGroceriesFromWeek() {
            this.isGeneratingGroceries = true;
            try {
                const start = this.weekDays[0].iso;
                const end = this.weekDays[6].iso;
                const res = await fetch('/api/groceries/generate', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ start_date: start, end_date: end, clear_existing: false })
                });
                if (res.ok) {
                    const data = await res.json();
                    const count = data.items ? data.items.length : (Array.isArray(data) ? data.length : 0);
                    this.isAiOptimizingGroceries = true;
                    if (this._rationalizeTimeout) clearTimeout(this._rationalizeTimeout);
                    this._rationalizeTimeout = setTimeout(() => {
                        this.isAiOptimizingGroceries = false;
                        this.fetchGroceries(true);
                    }, 35000);
                    this.currentTab = 'groceries';
                    this.fetchGroceries(true);
                    this.showToast(`🛒 Added ${count} items! AI is optimizing...`);
                } else {
                    this.showToast('Failed to generate grocery list');
                }
            } catch (err) {
                this.showToast(`Error: ${err.message}`);
            } finally {
                this.isGeneratingGroceries = false;
            }
        },

};
