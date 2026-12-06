#!/usr/bin/env python3
"""
One-Shot Recipe Database Metric Converter.
Converts all recipe quantities, temperatures (°F -> °C), measurements (inches -> cm),
and US ingredients (half-and-half, cilantro, all-purpose flour) to UK Metric standard.

Usage:
    python3 scripts/convert_all_recipes_to_metric.py
"""

import sys
import json
import shutil
import logging
from pathlib import Path
from datetime import datetime, timezone

# Add project root to path
ROOT_DIR = Path(__file__).parent.parent.resolve()
sys.path.insert(0, str(ROOT_DIR))

from app.config import DB_PATH, BACKUPS_DIR, GEMINI_LITE_MODEL, GEMINI_MODEL, LEGACY_RECIPES_DIR
from app.db import db_session, init_db
from app.services.gemini_service import get_gemini_client

logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(levelname)s] %(message)s")
logger = logging.getLogger("metric_converter")


def backup_database():
    """Create a safety backup before running migration."""
    BACKUPS_DIR.mkdir(parents=True, exist_ok=True)
    timestamp = datetime.now().strftime("%Y%m%d_%H%M%S")
    backup_file = BACKUPS_DIR / f"mealplanner_pre_metric_{timestamp}.db"
    shutil.copy2(DB_PATH, backup_file)
    logger.info(f"Database backed up to {backup_file}")
    return backup_file


def convert_batch_with_gemini(client, recipes_batch: list[dict]) -> list[dict]:
    """Convert a batch of recipes using Gemini Flash Lite."""
    payload = [
        {
            "id": r["id"],
            "name": r["name"],
            "ingredients": r["ingredients"],
            "instructions": r["instructions"]
        }
        for r in recipes_batch
    ]

    prompt = f"""
You are an expert UK culinary editor.
Convert all ingredients and instructions in the following recipes into standard UK METRIC:
1. Standard METRIC quantities (g, kg, ml, L, 400g/800g cans). Keep spoon measurements (tbsp, tsp) or whole counts where standard.
2. UK Supermarket terminology & substitutions:
   - 'coriander' (for cilantro), 'courgette' (for zucchini), 'aubergine' (for eggplant), 'plain flour' (for all-purpose flour), 'double cream' (for heavy cream), 'cornflour' (for cornstarch), 'spring onions' (for scallions), 'bicarbonate of soda' (for baking soda), 'icing sugar' (for powdered sugar).
   - For US items not standard in UK supermarkets (half-and-half, kosher salt, graham crackers, Monterey Jack), provide the UK supermarket substitution in parentheses:
     • e.g. "120 ml half-and-half (UK sub: 60ml milk + 60ml double cream)"
     • e.g. "100 g graham cracker crumbs (UK sub: digestive biscuits)"
     • e.g. "1 tsp kosher salt (UK: 1/2 tsp fine table salt or Maldon flaky salt)"
3. In instructions, convert Fahrenheit temperatures to Celsius (e.g. 400°F -> 200°C (400°F); 350°F -> 180°C (350°F); 450°F -> 230°C (450°F)) and inches to cm (e.g. 10-inch skillet -> 25 cm skillet, 1/2-inch dice -> 1 cm dice).

Recipes to convert:
{json.dumps(payload, indent=2)}

Respond ONLY in valid JSON matching this schema:
[
  {{
    "id": "recipe_id",
    "ingredients": ["converted ingredient 1", "converted ingredient 2"],
    "instructions": ["converted instruction 1", "converted instruction 2"]
  }}
]
"""
    target_model = GEMINI_LITE_MODEL or GEMINI_MODEL
    interaction = client.interactions.create(
        model=target_model,
        input=prompt,
        response_format={"type": "text", "mime_type": "application/json"}
    )
    return json.loads(interaction.output_text)


def run_migration():
    """Execute one-shot metric conversion across all recipes in the SQLite database."""
    init_db()
    backup_database()

    client = get_gemini_client()
    if not client:
        logger.error("GEMINI_API_KEY is required to run the metric converter.")
        sys.exit(1)

    with db_session() as conn:
        cursor = conn.cursor()
        cursor.execute("SELECT id, name, ingredients, instructions FROM recipes ORDER BY name ASC;")
        rows = cursor.fetchall()
        all_recipes = []
        for row in rows:
            all_recipes.append({
                "id": row["id"],
                "name": row["name"],
                "ingredients": json.loads(row["ingredients"]),
                "instructions": json.loads(row["instructions"])
            })

    total = len(all_recipes)
    logger.info(f"Found {total} recipes to convert to UK Metric standard.")

    batch_size = 5
    converted_map = {}

    for i in range(0, total, batch_size):
        batch = all_recipes[i:i + batch_size]
        logger.info(f"Converting batch {i + 1}-{min(i + batch_size, total)} of {total} with {GEMINI_LITE_MODEL}...")
        try:
            results = convert_batch_with_gemini(client, batch)
            for res in results:
                converted_map[res["id"]] = res
        except Exception as e:
            logger.error(f"Error converting batch {i + 1}-{min(i + batch_size, total)}: {e}")

    logger.info(f"Successfully converted {len(converted_map)} recipes. Updating database and catalog files...")

    now_iso = datetime.now(timezone.utc).isoformat()
    with db_session() as conn:
        cursor = conn.cursor()
        for r_id, conv in converted_map.items():
            cursor.execute("""
                UPDATE recipes SET
                    ingredients = ?,
                    instructions = ?,
                    updated_at = ?
                WHERE id = ?;
            """, (
                json.dumps(conv["ingredients"]),
                json.dumps(conv["instructions"]),
                now_iso,
                r_id
            ))

            # Also update Nextcloud recipe.json if folder exists on filesystem
            recipe_dir = LEGACY_RECIPES_DIR / r_id
            json_file = recipe_dir / "recipe.json"
            if json_file.exists():
                try:
                    with open(json_file, "r", encoding="utf-8") as f:
                        file_data = json.load(f)
                    file_data["recipeIngredient"] = conv["ingredients"]
                    file_data["recipeInstructions"] = [
                        {"@type": "HowToStep", "text": step} if isinstance(step, str) else step
                        for step in conv["instructions"]
                    ]
                    with open(json_file, "w", encoding="utf-8") as f:
                        json.dump(file_data, f, indent=2, ensure_ascii=False)
                except Exception as e:
                    logger.warning(f"Could not update {json_file}: {e}")

    logger.info("✨ One-shot UK Metric conversion complete!")


if __name__ == "__main__":
    run_migration()
