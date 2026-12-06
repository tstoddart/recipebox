/* The Recipe Box — AI Kitchen Chef Chat */
window.RecipeBoxChat = {
        // --- Gemini AI Assistant Chat ---
        initChat() {
            try {
                const saved = localStorage.getItem('chef_chat_history');
                if (saved) {
                    const parsed = JSON.parse(saved);
                    if (Array.isArray(parsed) && parsed.length > 0) {
                        this.chatMessages = parsed;
                    }
                }
            } catch (e) {}
        },

        saveChat() {
            try {
                localStorage.setItem('chef_chat_history', JSON.stringify(this.chatMessages));
            } catch (e) {}
        },

        clearChat() {
            this.stopChat();
            this.editingChatIndex = null;
            this.editingChatText = '';
            this.chatMessages = [
                {
                    role: 'model',
                    content: 'Hello! What are we cooking? Ask for dinner ideas from The Recipe Box, ingredient swaps, or a weekly meal plan.'
                }
            ];
            try {
                localStorage.removeItem('chef_chat_history');
            } catch (e) {}
            this.showToast('Chat history cleared');
        },

        stopChat() {
            if (this.chatAbortController) {
                this.chatAbortController.abort();
                this.chatAbortController = null;
            }
        },

        startEditChat(index) {
            const msg = this.chatMessages[index];
            if (!msg) return;
            this.editingChatIndex = index;
            this.editingChatText = msg.content;
        },

        cancelEditChat() {
            this.editingChatIndex = null;
            this.editingChatText = '';
        },

        async saveEditChat(index) {
            const updatedText = this.editingChatText.trim();
            if (!updatedText) return;
            if (this.isChatLoading) {
                this.stopChat();
            }
            this.chatMessages = this.chatMessages.slice(0, index);
            this.editingChatIndex = null;
            this.editingChatText = '';
            await this.sendChatMessage(updatedText);
        },

        scrollChatToBottom(smooth = false) {
            this.$nextTick(() => {
                requestAnimationFrame(() => {
                    const box = document.getElementById('chat-scroll-box');
                    if (!box) return;
                    if (smooth && box.scrollTo) {
                        box.scrollTo({ top: box.scrollHeight, behavior: 'smooth' });
                    } else {
                        box.scrollTop = box.scrollHeight;
                    }
                    this.chatAtBottom = true;
                });
            });
        },

        onChatScroll(e) {
            const el = e.target;
            if (!el) return;
            const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
            this.chatAtBottom = distanceFromBottom < 100;
        },

        async sendChatMessage(customPrompt = null) {
            const promptText = customPrompt || this.chatInput.trim();
            if (!promptText || this.isChatLoading) return;

            this.chatMessages.push({ role: 'user', content: promptText });
            if (!customPrompt) this.chatInput = '';
            this.isChatLoading = true;
            this.chatAbortController = new AbortController();
            this.saveChat();

            // Scroll chat to bottom
            this.$nextTick(() => {
                const box = document.getElementById('chat-scroll-box');
                if (box) box.scrollTop = box.scrollHeight;
            });

            const requestId = (window.crypto && crypto.randomUUID)
                ? crypto.randomUUID()
                : `chat-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;

            try {
                const res = await fetch('/api/chat', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ messages: this.chatMessages, request_id: requestId }),
                    signal: this.chatAbortController.signal
                });

                if (res.ok) {
                    const data = await res.json();
                    this.chatMessages.push({
                        role: 'model',
                        content: data.reply,
                        actions: data.actions || []
                    });
                    this.saveChat();
                } else {
                    this.chatMessages.push({
                        role: 'model',
                        content: '⚠️ Failed to get response from the AI chef. Please check your AI provider configuration.'
                    });
                    this.saveChat();
                }
            } catch (err) {
                if (err.name === 'AbortError') {
                    this.showToast('Response stopped');
                } else {
                    // Mobile PWA socket drop (e.g. screen locked mid-reply) — server keeps running
                    // on a detached context, so recover the completed reply via /api/chat/status.
                    const recovered = await this.recoverChatResult(requestId);
                    if (recovered) {
                        this.chatMessages.push({
                            role: 'model',
                            content: recovered.reply,
                            actions: recovered.actions || []
                        });
                        this.saveChat();
                        this.fetchPlan(true);
                        this.fetchGroceries(true);
                    } else {
                        this.chatMessages.push({
                            role: 'model',
                            content: '⚠️ Connection was interrupted before the reply finished. Check your planner — any saved meals may already be there, or try again.'
                        });
                        this.saveChat();
                        this.fetchPlan(true);
                    }
                }
            } finally {
                this.isChatLoading = false;
                this.chatAbortController = null;
                this.$nextTick(() => {
                    const box = document.getElementById('chat-scroll-box');
                    if (box) box.scrollTop = box.scrollHeight;
                });
            }
        },

        async recoverChatResult(requestId) {
            const deadline = Date.now() + 120000; // Wait up to 2 minutes for detached server job
            while (Date.now() < deadline) {
                if (this.chatAbortController && this.chatAbortController.signal.aborted) {
                    return null;
                }
                if (document.visibilityState === 'hidden') {
                    await new Promise(resolve => {
                        const onVis = () => {
                            if (document.visibilityState === 'visible') {
                                document.removeEventListener('visibilitychange', onVis);
                                resolve();
                            }
                        };
                        document.addEventListener('visibilitychange', onVis);
                        setTimeout(() => {
                            document.removeEventListener('visibilitychange', onVis);
                            resolve();
                        }, 3000);
                    });
                    continue;
                }
                try {
                    const res = await fetch(`/api/chat/status/${encodeURIComponent(requestId)}`);
                    if (res.ok) {
                        const job = await res.json();
                        if (job.status === 'done' && job.response) {
                            return job.response;
                        }
                        if (job.status === 'error') {
                            return null;
                        }
                    } else if (res.status === 404) {
                        return null;
                    }
                } catch (e) {
                    // Network still waking up after screen unlock; keep retrying
                }
                await new Promise(r => setTimeout(r, 2000));
            }
            return null;
        },

        async executeAction(action, msgIndex, actionIndex) {
            action.loading = true;
            try {
                const res = await fetch('/api/chat/execute-action', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ action })
                });

                if (res.ok) {
                    const result = await res.json();
                    action.loading = false;
                    action.applied = true;

                    if (this.chatMessages[msgIndex]?.actions?.[actionIndex]) {
                        this.chatMessages[msgIndex].actions[actionIndex].applied = true;
                        this.chatMessages[msgIndex].actions[actionIndex].loading = false;
                    }

                    // Propagate recipe_id to any sibling actions in this message that refer to the same recipe
                    if (result.recipe_id && this.chatMessages[msgIndex]?.actions) {
                        const targetName = (result.recipe?.name || action.recipe?.name || action.recipe_name || '').toLowerCase().trim();
                        this.chatMessages[msgIndex].actions.forEach((peerAct, pIdx) => {
                            if (pIdx === actionIndex) return;
                            const peerName = (peerAct.recipe?.name || peerAct.recipe_name || '').toLowerCase().trim();
                            if (!peerAct.recipe_id && (peerName === targetName || !peerName)) {
                                peerAct.recipe_id = result.recipe_id;
                            }
                        });
                    }

                    this.chatMessages = [...this.chatMessages];
                    this.saveChat();

                    this.showToast(`✅ ${result.message}`);
                    await this.fetchPlan(true);
                    await this.fetchGroceries(true);
                    if (result.recipe_id || action.type === 'save_recipe' || action.type === 'create_recipe') {
                        await this.fetchRecipes(true);
                        if (result.recipe_id) {
                            await this.openRecipeById(result.recipe_id);
                        }
                    }
                } else {
                    action.loading = false;
                    const errData = await res.json().catch(() => ({}));
                    this.showToast(`Failed: ${errData.detail || 'Could not apply action'}`);
                }
            } catch (err) {
                action.loading = false;
                this.showToast(`Error: ${err.message}`);
            }
        },

        handleChatLinkClick(e) {
            const link = e.target.closest('a');
            if (!link) return;
            const href = link.getAttribute('href');
            if (!href) return;

            // In-app recipe link: /recipes/{id} or #recipe-{id}
            const recipeMatch = href.match(/^\/?(?:recipes\/|#recipe-)([^?#]+)/);
            if (recipeMatch) {
                e.preventDefault();
                const recipeId = recipeMatch[1];
                this.openRecipeById(recipeId);
                return;
            }

            // In-app planner link: /planner
            if (href.startsWith('/planner') || href.startsWith('#planner')) {
                e.preventDefault();
                this.currentTab = 'planner';
                try {
                    const urlObj = new URL(href, window.location.origin);
                    const dateParam = urlObj.searchParams.get('date');
                    if (dateParam && /^\d{4}-\d{2}-\d{2}$/.test(dateParam)) {
                        this.weekStart = this.getMonday(new Date(dateParam + 'T12:00:00'));
                        this.fetchPlan();
                    }
                } catch (err) {}
                return;
            }

            // In-app groceries link: /groceries
            if (href.startsWith('/groceries') || href.startsWith('#groceries')) {
                e.preventDefault();
                this.currentTab = 'groceries';
                return;
            }

            // In-app recipes catalog: /recipes
            if (href === '/recipes' || href === '#recipes') {
                e.preventDefault();
                this.currentTab = 'recipes';
                return;
            }
        },

};
