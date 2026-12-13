
DEFAULT_LOG_PATH='rats_system.log'
DEFAULT_LOG_LEVEL='INFO'
DEFAULT_CONFIG_PATH='config.ini'
# ============================================================================
# Message Templates (shared by all implementations)
# ============================================================================

GIVE_FOOD_LOG_MESSAGE = "Took {latency:.2f} seconds to give {amount_food} amount of {type_of_food} food"
SEND_TOUCH_TASK_LOG_MESSAGE = "{touch_status} touch event. Recieved touch on index {i} with latency {latency:.2f}. Expected index {expected_index}"
HOUSE_LIGHT_SWITCH_LOG_MESSAGE = "House light turned {light_status}"
SCRIPT_PARAMETERS_LOG_MESSAGE = "Script parameters: allow_multiple_touches={allow_multiple_touches}, touch_task_timeout={touch_task_timeout}, food_reward_amount={food_reward_amount}, num_trials={num_trials}, inter_trial_interval={inter_trial_interval}"
SESSION_START_LOG_MESSAGE = "Session started for mouse_id: {mouse_id}"
