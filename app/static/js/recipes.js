/* The Recipe Box — Recipes, Cook Mode, Timers & Import */
window.RecipeBoxRecipes = {
        // --- Recipe Management ---
        async fetchRecipes(silent = false) {
            if (!silent) this.isLoadingRecipes = true;
            try {
                const params = new URLSearchParams();
                if (this.searchQuery.trim()) params.append('q', this.searchQuery.trim());
                if (this.selectedCategory) params.append('category', this.selectedCategory);
                if (this.selectedTag) params.append('tag', this.selectedTag);
                if (this.favoritesOnly) params.append('favorite', 'true');

                const res = await fetch(`/api/recipes?${params.toString()}`);
                if (res.ok) {
                    this.recipes = await res.json();
                    this.applyRecipeSorting();
                    if (this.selectedRecipe) {
                        const match = this.recipes.find(r => r.id === this.selectedRecipe.id);
                        if (match) {
                            this.selectedRecipe.image_filename = match.image_filename;
                            this.selectedRecipe.is_ai_image = match.is_ai_image;
                        }
                    }
                }
            } catch (err) {
                console.error('Error fetching recipes:', err);
            } finally {
                this.isLoadingRecipes = false;
            }
        },

        applyRecipeSorting() {
            if (this.sortBy === 'name') {
                this.recipes.sort((a, b) => a.name.localeCompare(b.name));
            } else if (this.sortBy === 'time') {
                this.recipes.sort((a, b) => (a.total_time_minutes || 999) - (b.total_time_minutes || 999));
            } else if (this.sortBy === 'fav') {
                this.recipes.sort((a, b) => (b.favorite || 0) - (a.favorite || 0));
            }
        },

        async fetchCategories() {
            try {
                const res = await fetch('/api/recipes/categories');
                if (res.ok) {
                    this.categories = await res.json();
                }
            } catch (err) {
                console.error('Error fetching categories:', err);
            }
        },

        async fetchTags() {
            try {
                const res = await fetch('/api/recipes/tags');
                if (res.ok) {
                    this.availableTags = await res.json();
                }
            } catch (err) {
                console.error('Error fetching tags:', err);
            }
        },

        toggleTagFilter(tag) {
            if (this.selectedTag === tag) {
                this.selectedTag = '';
            } else {
                this.selectedTag = tag;
            }
            this.fetchRecipes();
        },

        get filteredTagSuggestions() {
            if (!this.newTagInput || !this.selectedRecipe) return [];
            const query = this.newTagInput.trim().toLowerCase().replace(/^#/, '');
            if (!query) return [];

            const existing = new Set((this.selectedRecipe.keywords || []).map(t => String(t).toLowerCase().replace(/^#/, '')));

            const matches = (this.availableTags || [])
                .filter(t => {
                    const cleanTag = String(t.tag || '').toLowerCase().replace(/^#/, '');
                    return !existing.has(cleanTag) && cleanTag.includes(query);
                })
                .sort((a, b) => {
                    const cleanA = String(a.tag || '').toLowerCase().replace(/^#/, '');
                    const cleanB = String(b.tag || '').toLowerCase().replace(/^#/, '');
                    const startsA = cleanA.startsWith(query);
                    const startsB = cleanB.startsWith(query);
                    if (startsA && !startsB) return -1;
                    if (!startsA && startsB) return 1;
                    return (b.count || 0) - (a.count || 0);
                });

            return matches.slice(0, 8);
        },

        handleTagInputKeydown(e) {
            const suggestions = this.filteredTagSuggestions;

            if (e.key === 'ArrowDown') {
                if (!this.tagAutocompleteOpen) {
                    this.tagAutocompleteOpen = true;
                    this.tagAutocompleteIndex = 0;
                } else if (suggestions.length > 0) {
                    this.tagAutocompleteIndex = (this.tagAutocompleteIndex + 1) % suggestions.length;
                }
                e.preventDefault();
                return;
            }

            if (e.key === 'ArrowUp') {
                if (this.tagAutocompleteOpen && suggestions.length > 0) {
                    this.tagAutocompleteIndex = (this.tagAutocompleteIndex - 1 + suggestions.length) % suggestions.length;
                    e.preventDefault();
                }
                return;
            }

            if (e.key === 'Enter') {
                e.preventDefault();
                if (this.tagAutocompleteOpen && this.tagAutocompleteIndex >= 0 && suggestions[this.tagAutocompleteIndex]) {
                    this.addTagToCurrentRecipe(suggestions[this.tagAutocompleteIndex].tag);
                } else {
                    this.addTagToCurrentRecipe();
                }
                this.tagAutocompleteOpen = false;
                this.tagAutocompleteIndex = -1;
                return;
            }

            if (e.key === 'Tab') {
                if (this.tagAutocompleteOpen && suggestions.length > 0) {
                    e.preventDefault();
                    const target = this.tagAutocompleteIndex >= 0 ? suggestions[this.tagAutocompleteIndex] : suggestions[0];
                    this.addTagToCurrentRecipe(target.tag);
                    this.tagAutocompleteOpen = false;
                    this.tagAutocompleteIndex = -1;
                }
                return;
            }

            if (e.key === 'Escape') {
                this.tagAutocompleteOpen = false;
                this.tagAutocompleteIndex = -1;
                return;
            }
        },

        selectTagSuggestion(tag) {
            this.addTagToCurrentRecipe(tag);
            this.tagAutocompleteOpen = false;
            this.tagAutocompleteIndex = -1;
        },

        async addTagToCurrentRecipe(explicitTag = null) {
            if (!this.selectedRecipe) return;
            const tagToAdd = (explicitTag || this.newTagInput || '').trim();
            if (!tagToAdd) return;

            try {
                const res = await fetch(`/api/recipes/${this.selectedRecipe.id}/tags`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ tag: tagToAdd })
                });
                if (res.ok) {
                    const updated = await res.json();
                    this.selectedRecipe.keywords = updated.keywords || [];
                    this.selectedRecipe.tags = updated.tags || updated.keywords || [];
                    this.newTagInput = '';
                    this.tagAutocompleteOpen = false;
                    this.tagAutocompleteIndex = -1;
                    this.showToast(`🏷️ Tag added: ${tagToAdd.startsWith('#') ? tagToAdd : '#' + tagToAdd}`);
                    this.fetchTags();
                    this.fetchRecipes(true);
                } else {
                    const err = await res.json().catch(() => ({}));
                    this.showToast(`⚠️ ${err.detail || 'Could not add tag'}`);
                }
            } catch (err) {
                console.error('Error adding tag:', err);
                this.showToast('⚠️ Error adding tag');
            }
        },

        async removeTagFromCurrentRecipe(tag) {
            if (!this.selectedRecipe) return;
            try {
                const res = await fetch(`/api/recipes/${this.selectedRecipe.id}/tags/${encodeURIComponent(tag)}`, {
                    method: 'DELETE'
                });
                if (res.ok) {
                    const updated = await res.json();
                    this.selectedRecipe.keywords = updated.keywords || [];
                    this.selectedRecipe.tags = updated.tags || updated.keywords || [];
                    this.showToast(`🗑️ Removed tag: ${tag}`);
                    this.fetchTags();
                    this.fetchRecipes(true);
                }
            } catch (err) {
                console.error('Error removing tag:', err);
            }
        },

        async autoTagCurrentRecipe() {
            if (!this.selectedRecipe) return;
            try {
                const res = await fetch(`/api/recipes/${this.selectedRecipe.id}/auto-tag`, {
                    method: 'POST'
                });
                if (res.ok) {
                    const updated = await res.json();
                    this.selectedRecipe.keywords = updated.keywords || [];
                    this.selectedRecipe.tags = updated.tags || updated.keywords || [];
                    this.showToast('✨ Smart tags refreshed!');
                    this.fetchTags();
                    this.fetchRecipes(true);
                }
            } catch (err) {
                console.error('Error auto-tagging recipe:', err);
            }
        },

        openRecipe(recipe, targetServings = null, updateUrl = true) {
            this.selectedRecipe = recipe;
            this.newTagInput = '';
            this.tagAutocompleteOpen = false;
            this.tagAutocompleteIndex = -1;
            this.recipeBaseYield = this.parseYieldToNumber(recipe ? recipe.recipe_yield : null);
            this.recipeServings = targetServings !== null ? targetServings : this.recipeBaseYield;
            this.updateScaleFromServings();
            this.cookMode = false;
            this.cookStepIndex = 0;
            this.cookIngredientsOpen = false;
            this.showTagManager = false;
            this.preppedIngredients = {};
            this.completedSteps = {};
            this.recipeModalOpen = true;

            if (recipe && recipe.id) {
                const recipePath = `/recipes/${encodeURIComponent(recipe.id)}`;
                if (updateUrl && window.location.pathname !== recipePath) {
                    window.history.pushState({ recipeId: recipe.id }, '', recipePath);
                }
                document.title = `${recipe.name} — The Recipe Box`;
            }
        },

        async shareRecipe(recipe) {
            if (!recipe || !recipe.id) return;
            const url = `${window.location.origin}/recipes/${encodeURIComponent(recipe.id)}`;
            if (navigator.share) {
                try {
                    await navigator.share({
                        title: recipe.name,
                        text: recipe.name,
                        url
                    });
                    return;
                } catch (err) {
                    if (err && err.name === 'AbortError') return;
                }
            }
            try {
                await navigator.clipboard.writeText(url);
                this.showToast('Recipe link copied');
            } catch (err) {
                const ta = document.createElement('textarea');
                ta.value = url;
                ta.style.position = 'fixed';
                ta.style.opacity = '0';
                document.body.appendChild(ta);
                ta.select();
                document.execCommand('copy');
                document.body.removeChild(ta);
                this.showToast('Recipe link copied');
            }
        },

        isDisplayTag(tag) {
            if (!tag) return false;
            const clean = String(tag).toLowerCase().replace(/^#/, '').trim();
            if (!clean) return false;
            const hidden = new Set(['ai-generated', 'imported', 'photo-import', 'manual']);
            if (hidden.has(clean)) return false;
            // Hide scraped long SEO slugs (e.g. #15-minute-chickpea-peanut-butter-curry)
            if (clean.length > 20 || (clean.match(/-/g) || []).length >= 3) return false;
            return true;
        },

        get curatedTags() {
            return (this.availableTags || [])
                .filter(t => this.isDisplayTag(t.tag) && (t.count || 0) >= 2)
                .slice(0, 12);
        },

        getCardTags(recipe) {
            return (recipe?.keywords || []).filter(t => this.isDisplayTag(t)).slice(0, 2);
        },

        get tonightsDinner() {
            if (!this.planEntries || !this.planEntries.length) return null;
            const now = new Date();
            const todayIso = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;
            const todays = this.planEntries.filter(e => e.date === todayIso);
            if (!todays.length) return null;
            const pick = todays.find(e => e.slot === 'dinner') || todays[0];
            const recipe = pick.recipe || (pick.recipe_id ? this.recipes.find(r => r.id === pick.recipe_id) : null);
            return { entry: pick, recipe };
        },

        get activeTimersList() {
            return Object.entries(this.activeTimers || {}).map(([id, t]) => ({ id, ...t }));
        },

        prevCookStep() {
            if (this.cookStepIndex > 0) this.cookStepIndex--;
        },

        nextCookStep() {
            const total = (this.selectedRecipe?.instructions || []).length;
            if (this.cookStepIndex < total - 1) {
                this.completedSteps[this.cookStepIndex] = true;
                this.cookStepIndex++;
            } else {
                this.completedSteps[this.cookStepIndex] = true;
                this.disableCookMode();
                this.showToast('Dinner is served!');
            }
        },

        setRecipeServings(val) {
            const parsed = parseInt(val);
            const num = isNaN(parsed) ? (this.recipeBaseYield || 4) : Math.max(1, Math.min(100, parsed));
            this.recipeServings = num;
            this.updateScaleFromServings();
        },

        updateScaleFromServings() {
            const base = this.recipeBaseYield || 4;
            const current = Math.max(1, parseInt(this.recipeServings) || 1);
            this.recipeScale = current / base;
        },

        openScheduleFromRecipe(recipe) {
            if (!recipe) return;
            const todayIso = new Date().toISOString().split('T')[0];
            this.planTargetDate = todayIso;
            this.planTargetSlot = 'dinner';
            this.planSearchQuery = '';
            this.planCustomTitle = '';
            this.planServings = this.recipeServings || this.parseYieldToNumber(recipe.recipe_yield) || 2;
            this.planModalOpen = true;
        },

        async openRecipeById(recipeId, targetServings = null, updateUrl = true) {
            if (!recipeId) return;
            const existing = this.recipes.find(r => r.id === recipeId);
            if (existing) {
                this.openRecipe(existing, targetServings, updateUrl);
                return;
            }
            try {
                const res = await fetch(`/api/recipes/${encodeURIComponent(recipeId)}`);
                if (res.ok) {
                    const full = await res.json();
                    this.openRecipe(full, targetServings, updateUrl);
                } else if (res.status === 404) {
                    this.showToast('⚠️ Recipe not found in library. Tap "Save to Library" in chat first!');
                }
            } catch (err) {
                console.error('Failed to open recipe by ID', err);
            }
        },

        closeRecipe(updateUrl = true) {
            this.recipeModalOpen = false;
            this.disableCookMode();
            this.selectedRecipe = null;
            document.title = 'The Recipe Box';
            if (updateUrl && window.location.pathname.startsWith('/recipes/')) {
                const targetPath = this.getTabPath(this.currentTab);
                window.history.pushState({ tab: this.currentTab }, '', targetPath);
            }
        },

        async toggleRecipeFav(recipe, event) {
            if (event) event.stopPropagation();
            try {
                const res = await fetch(`/api/recipes/${recipe.id}/favorite`, { method: 'POST' });
                if (res.ok) {
                    const updated = await res.json();
                    recipe.favorite = updated.favorite;
                    if (this.selectedRecipe && this.selectedRecipe.id === recipe.id) {
                        this.selectedRecipe.favorite = updated.favorite;
                    }
                    this.showToast(updated.favorite ? 'Added to favorites ❤️' : 'Removed from favorites');
                }
            } catch (err) {
                this.showToast('Failed to update favorite');
            }
        },

        async deleteCurrentRecipe() {
            if (!this.selectedRecipe) return;
            if (!confirm(`Are you sure you want to delete "${this.selectedRecipe.name}"?`)) return;

            try {
                const res = await fetch(`/api/recipes/${this.selectedRecipe.id}`, { method: 'DELETE' });
                if (res.ok) {
                    this.showToast('Recipe deleted');
                    this.closeRecipe();
                    this.fetchRecipes();
                }
            } catch (err) {
                this.showToast('Failed to delete recipe');
            }
        },

        // --- Cook Mode & Screen Wake Lock ---
        async toggleCookMode() {
            this.cookMode = !this.cookMode;
            if (this.cookMode) {
                this.cookStepIndex = 0;
                this.cookIngredientsOpen = false;
                await this.requestWakeLock();
                this.showToast('Cook mode on — screen will stay awake');
            } else {
                this.disableCookMode();
                this.showToast('Cook mode off');
            }
        },

        async requestWakeLock() {
            if ('wakeLock' in navigator) {
                try {
                    this.wakeLockSentinel = await navigator.wakeLock.request('screen');
                } catch (err) {
                    console.log('Wake Lock request error:', err);
                }
            }
        },

        disableCookMode() {
            this.cookMode = false;
            if (this.wakeLockSentinel) {
                this.wakeLockSentinel.release().catch(() => {});
                this.wakeLockSentinel = null;
            }
        },

        parseYieldToNumber(rawYield) {
            if (!rawYield) return 4;
            const s = String(rawYield).trim();
            const rangeMatch = s.match(/(\d+(?:\.\d+)?)\s*(?:–|-|to)\s*(\d+(?:\.\d+)?)/i);
            if (rangeMatch) return Math.round(parseFloat(rangeMatch[1])) || 4;
            const singleMatch = s.match(/(\d+(?:\.\d+)?)/);
            if (singleMatch) return Math.round(parseFloat(singleMatch[1])) || 4;
            return 4;
        },

        formatServings(rawYield) {
            if (!rawYield) return 'Serves 4';
            const s = String(rawYield).trim();
            if (!s) return 'Serves 4';
            if (/^\d+$/.test(s)) {
                return 'Serves ' + s;
            }
            const m = s.match(/^(\d+)\s*(?:servings?|people|portions?)$/i);
            if (m) {
                return 'Serves ' + m[1];
            }
            if (/^serves\b/i.test(s)) {
                return s;
            }
            return 'Serves ' + s;
        },

        getScaledServings(rawYield) {
            const scale = this.recipeScale || 1.0;
            if (!rawYield) {
                const scaled = 4 * scale;
                return (Math.round(scaled * 10) / 10).toString();
            }
            const s = String(rawYield).trim();
            
            // Check range e.g. '4-6', '4 to 6', 'serves 4-6'
            const rangeMatch = s.match(/(\d+)\s*(?:–|-|to)\s*(\d+)/i);
            if (rangeMatch) {
                const n1 = parseFloat(rangeMatch[1]);
                const n2 = parseFloat(rangeMatch[2]);
                const s1 = Math.round(n1 * scale * 10) / 10;
                const s2 = Math.round(n2 * scale * 10) / 10;
                const sep = s.includes('to') ? ' to ' : '–';
                return s1 + sep + s2;
            }
            
            // Check single number with optional unit e.g. '4', '4 servings', '24 cookies'
            const singleMatch = s.match(/(\d+(?:\.\d+)?)\s*(.*)/);
            if (singleMatch) {
                const num = parseFloat(singleMatch[1]);
                const unit = singleMatch[2].trim();
                const scaled = Math.round(num * scale * 10) / 10;
                if (!unit || /^(?:servings?|people|portions?)$/i.test(unit)) {
                    return scaled.toString();
                }
                return scaled + ' ' + unit;
            }
            
            return s;
        },

        formatScaledNumber(num) {
            const tolerance = 0.02;
            const whole = Math.floor(num);
            const frac = num - whole;
            
            const fracMap = [
                { val: 0.125, str: '⅛' },
                { val: 0.25,  str: '¼' },
                { val: 0.333, str: '⅓' },
                { val: 0.5,   str: '½' },
                { val: 0.666, str: '⅔' },
                { val: 0.75,  str: '¾' }
            ];
            
            for (const f of fracMap) {
                if (Math.abs(frac - f.val) < tolerance) {
                    return whole > 0 ? (whole + ' ' + f.str) : f.str;
                }
            }
            
            if (Math.abs(frac) < tolerance || Math.abs(frac - 1.0) < tolerance) {
                return Math.round(num).toString();
            }
            
            return (Math.round(num * 10) / 10).toString();
        },

        parseNumberToken(token) {
            const fractions = {'½': 0.5, '⅓': 0.333, '⅔': 0.666, '¼': 0.25, '¾': 0.75, '⅛': 0.125};
            let val = 0;
            let clean = token.trim();
            for (let [char, fval] of Object.entries(fractions)) {
                if (clean.includes(char)) {
                    clean = clean.replace(char, '').trim();
                    val += fval;
                }
            }
            if (clean) {
                if (clean.includes('/')) {
                    const [n, d] = clean.split('/');
                    val += parseFloat(n) / parseFloat(d);
                } else {
                    val += parseFloat(clean);
                }
            }
            return val;
        },

        // Dynamic Ingredient Quantity Scaler
        scaleIngredient(raw) {
            if (!raw) return '';
            if (this.recipeScale === 1.0) return raw;

            // Check for optional leading prefix like 'About ' or 'Around '
            const prefixMatch = raw.match(/^(About\s+|Around\s+)/i);
            const prefix = prefixMatch ? prefixMatch[0] : '';
            const body = raw.slice(prefix.length);

            // 1. Range match: e.g. '6–8', '6-8', '4 to 6'
            const rangeMatch = body.match(/^([\d\.\/½⅓⅔¼¾⅛]+)\s*(?:–|-|to)\s*([\d\.\/½⅓⅔¼¾⅛]+)(.*)$/i);
            if (rangeMatch) {
                const v1 = this.parseNumberToken(rangeMatch[1]);
                const v2 = this.parseNumberToken(rangeMatch[2]);
                const s1 = this.formatScaledNumber(v1 * this.recipeScale);
                const s2 = this.formatScaledNumber(v2 * this.recipeScale);
                const sep = rangeMatch[0].includes('to') ? ' to ' : (rangeMatch[0].includes('–') ? '–' : '-');
                return prefix + s1 + sep + s2 + rangeMatch[3];
            }

            // 2. Mixed fraction match: e.g. '1 1/2', '2 ½'
            const mixedMatch = body.match(/^(\d+)\s+([\d\/½⅓⅔¼¾⅛]+)(.*)$/);
            if (mixedMatch) {
                const whole = parseFloat(mixedMatch[1]);
                const frac = this.parseNumberToken(mixedMatch[2]);
                const total = (whole + frac) * this.recipeScale;
                return prefix + this.formatScaledNumber(total) + mixedMatch[3];
            }

            // 3. Simple leading number/fraction: e.g. '28 g', '1/2 tsp', '2 x 400g'
            const singleMatch = body.match(/^([\d\.\/½⅓⅔¼¾⅛]+)(.*)$/);
            if (singleMatch) {
                const val = this.parseNumberToken(singleMatch[1]);
                if (!isNaN(val) && val > 0) {
                    const scaled = this.formatScaledNumber(val * this.recipeScale);
                    return prefix + scaled + singleMatch[2];
                }
            }

            return raw;
        },

        // In-Step Countdown Timer Logic
        extractTimersFromText(text) {
            const matches = [];
            const regex = /(\d+)\s*(?:minutes?|mins?|hours?|hrs?|h|m)\b/gi;
            let m;
            while ((m = regex.exec(text)) !== null) {
                const raw = m[0];
                let seconds = 0;
                if (/hour|hr|h/i.test(raw)) {
                    seconds = parseInt(m[1]) * 3600;
                } else {
                    seconds = parseInt(m[1]) * 60;
                }
                matches.push({ label: raw, seconds });
            }
            return matches;
        },

        startStepTimer(timerId, label, totalSeconds) {
            if (this.activeTimers[timerId]) {
                clearInterval(this.activeTimers[timerId].intervalId);
                delete this.activeTimers[timerId];
                return;
            }

            const timerObj = {
                label,
                totalSeconds,
                secondsLeft: totalSeconds,
                intervalId: null
            };

            timerObj.intervalId = setInterval(() => {
                if (this.activeTimers[timerId]) {
                    this.activeTimers[timerId].secondsLeft--;
                    if (this.activeTimers[timerId].secondsLeft <= 0) {
                        clearInterval(this.activeTimers[timerId].intervalId);
                        this.triggerTimerAlarm(label);
                        delete this.activeTimers[timerId];
                    }
                }
            }, 1000);

            this.activeTimers[timerId] = timerObj;
            this.showToast(`⏱️ Timer started for ${label}`);
        },

        formatTimerSeconds(seconds) {
            const m = Math.floor(seconds / 60);
            const s = seconds % 60;
            return `${m}:${s < 10 ? '0' : ''}${s}`;
        },

        triggerTimerAlarm(label) {
            // Audio beep via Web Audio API (no external file required)
            try {
                const audioCtx = new (window.AudioContext || window.webkitAudioContext)();
                const osc = audioCtx.createOscillator();
                const gain = audioCtx.createGain();
                osc.type = 'sine';
                osc.frequency.setValueAtTime(880, audioCtx.currentTime); // A5 note
                gain.gain.setValueAtTime(0.5, audioCtx.currentTime);
                osc.connect(gain);
                gain.connect(audioCtx.destination);
                osc.start();
                osc.stop(audioCtx.currentTime + 1.2);
            } catch (e) {}

            if ('vibrate' in navigator) {
                navigator.vibrate([300, 150, 300, 150, 300]);
            }
            alert(`⏰ Timer Finished: ${label}!`);
        },

        // --- Recipe Import ---
        async pasteFromClipboard() {
            try {
                if (navigator.clipboard && navigator.clipboard.readText) {
                    const text = await navigator.clipboard.readText();
                    if (text && (text.startsWith('http://') || text.startsWith('https://'))) {
                        this.importUrl = text.trim();
                        this.showToast('📋 Pasted recipe URL from clipboard!');
                    } else if (text) {
                        this.importUrl = text.trim();
                    } else {
                        this.showToast('Clipboard is empty');
                    }
                } else {
                    this.showToast('Clipboard access not supported by browser');
                }
            } catch (err) {
                this.showToast('Please paste manually');
            }
        },

        async submitImport() {

            if (!this.importUrl.trim()) return;
            this.isImporting = true;
            try {
                const res = await fetch('/api/recipes/import', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ url: this.importUrl.trim() })
                });

                if (res.ok) {
                    const saved = await res.json();
                    this.showToast(`✅ Imported "${saved.name}"!`);
                    this.importUrl = '';
                    this.importModalOpen = false;
                    this.fetchRecipes();
                    this.openRecipe(saved);
                } else {
                    let errMsg = `Server returned ${res.status} ${res.statusText}`;
                    try {
                        const err = await res.json();
                        errMsg = err.detail || err.error || errMsg;
                    } catch (_) {}
                    alert(`Failed to import: ${errMsg}`);
                }
            } catch (err) {
                alert(`Import failed: ${err.message}`);
            } finally {
                this.isImporting = false;
            }
        },

        handlePhotoSelected(event) {
            const file = event.target.files && event.target.files[0];
            if (!file) return;
            this.photoFile = file;
            if (this.photoPreviewUrl) {
                URL.revokeObjectURL(this.photoPreviewUrl);
            }
            this.photoPreviewUrl = URL.createObjectURL(file);
        },

        clearSelectedPhoto() {
            this.photoFile = null;
            if (this.photoPreviewUrl) {
                URL.revokeObjectURL(this.photoPreviewUrl);
                this.photoPreviewUrl = null;
            }
            if (this.$refs.photoInput) {
                this.$refs.photoInput.value = '';
            }
        },

        async submitPhotoImport() {
            if (!this.photoFile) return;
            this.isImporting = true;
            this.photoImportStatus = 'Extracting recipe details with AI...';
            try {
                const formData = new FormData();
                formData.append('file', this.photoFile);
                formData.append('generate_hero', this.generateHeroImage ? 'true' : 'false');

                if (this.generateHeroImage) {
                    setTimeout(() => {
                        if (this.isImporting) {
                            this.photoImportStatus = 'Creating appetizing hero photograph with AI...';
                        }
                    }, 4000);
                }

                const res = await fetch('/api/recipes/import-photo', {
                    method: 'POST',
                    body: formData
                });

                if (res.ok) {
                    const saved = await res.json();
                    this.showToast(`✅ Added "${saved.name}"!`);
                    this.clearSelectedPhoto();
                    this.photoImportStatus = '';
                    this.importModalOpen = false;
                    await this.fetchRecipes();
                    this.openRecipe(saved);
                } else {
                    let errMsg = `Server returned ${res.status} ${res.statusText}`;
                    try {
                        const err = await res.json();
                        errMsg = err.detail || err.error || errMsg;
                    } catch (_) {}
                    alert(`Failed to import recipe photo: ${errMsg}`);
                }
            } catch (err) {
                alert(`Error processing recipe photo: ${err.message}`);
            } finally {
                this.isImporting = false;
                this.photoImportStatus = '';
            }
        },

        async regenerateHeroPhoto(recipeId) {
            if (!recipeId || this.isGeneratingHero) return;
            this.isGeneratingHero = true;
            try {
                const res = await fetch(`/api/recipes/${recipeId}/generate-hero`, { method: 'POST' });
                if (res.ok) {
                    const updated = await res.json();
                    if (this.selectedRecipe && this.selectedRecipe.id === recipeId) {
                        this.selectedRecipe.image_filename = updated.image_filename;
                        this.selectedRecipe.is_ai_image = true;
                    }
                    const idx = this.recipes.findIndex(r => r.id === recipeId);
                    if (idx !== -1) {
                        this.recipes[idx].image_filename = updated.image_filename;
                        this.recipes[idx].is_ai_image = true;
                    }
                    this.fetchRecipes(true);
                    this.showToast('✨ New hero photo generated!');
                } else {
                    let errMsg = `Server returned ${res.status} ${res.statusText}`;
                    try {
                        const err = await res.json();
                        errMsg = err.detail || err.error || errMsg;
                    } catch (_) {}
                    this.showToast(`Could not generate photo: ${errMsg}`);
                }
            } catch (err) {
                this.showToast(`Error generating hero photo: ${err.message}`);
            } finally {
                this.isGeneratingHero = false;
            }
        },

        formatLocalDate(d) {
            const year = d.getFullYear();
            const month = String(d.getMonth() + 1).padStart(2, '0');
            const day = String(d.getDate()).padStart(2, '0');
            return `${year}-${month}-${day}`;
        },

};
