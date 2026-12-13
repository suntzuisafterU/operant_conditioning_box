NOTE: AI SHOULD NEVER EDIT THIS FILE!

# control task script api

External facing API to allow users to write their own task scripts to control the hardware peripherals in the touch screen box.
We will write all of our tasks with this API, so the user can directly modify any of our pre-written tasks.


## Logging experiment data
Every single API call will produce timestamped log messages.
The logs for one session with one animal will land in a single log file.
Writers will hold a lock on that file while writing. This precaution should be sufficient, as even rapidity will be low.

## Waiting on response events
Due to the synchornous nature of the tasks, simple synchronous waits should be okay.
For example the animal must recieve and consume a food reward before getting the next touch screen task.

## Hardware Components that can be addressed (low level):

- Food dispenser (liquid or dry)
- Feeding success IR beam.
- Feeding area light.
- Touch bar/touch screen
- House light (punishment light)
- Camera? (maybe future)


## User facing Harware Component API (high level):

- give_food(amount : bounded numerical value)
    - synchronous wait. IF there is error detection, an internal procedure tries to resolve it and the method raises an exception on failure if the food can not be dispensed. 
    - HARDWARE ACTIONS:
        - Spin motor and pump to give good.
        - Turn on the food light.
        - Monitor the IR beam until food is recieved.
    - LOG MESSAGE: "Took {x} seconds to give {y} amount of {dry/wet} food"
    - Return success if animal is detected eating the food.

- send_touch_task(index : bounded integer of touch panel to light up, timeout_duration : real > 0, seconds to wait before returning failure)
    - NOTE: index parameter is singular for 5 touch/binary, is either singular or tuple of two for TUNL.
    - TO DESIGN: Should this support getting multiple wrong answers? Or to avoid poke poke poke wait a moment to make sure only 1 succesful poke happens?
    - synchronous wait.
    - LOG MESSAGE: "{Failed/Successful} touch event. Recieved touch on index {x} with latency {y}; {repeat for m touches if failure due to multitouch}"
    - Return success/failure and the index of the first touch. Index of touch is None if timeout_duration exceeded (or could raise?)

- house_light(on_or_off)
    - immediate return, assume it works?
    - LOG MESSAGE: "House light turned {on/off}"
    - OR: Async wait. Turns light on for specified duration.
        - Then we'll have to wait that duration also, seems redudant. Do we need a way to optionally do any of these thing async?


## Additional API methods (high level):
- init(specifications)
    - If this script has parameters to set that adjust the definition of the task, log those parameters here. Could be automatic picking up globals/locals, or could be explicitly the user indicating which parameters are used.

- wait(seconds) ???
    - Should we use a wrapper on waiting to create log messages, so that timelines are more easily reconstructed?


## Program organization
Each task is split into n steps.
The earlier versions are training tasks.
The final version is typically a research objective.
Our API programs should easily fit into this paradigm, of n ordered programs that are written together and treated as a single series.



## Five Choice Pseudocode
See the documentation at the top of the code file for the Five Choice task.




## TUNL Pseudocode (see TUNL paper in /papers)

```
# initiate sample phase when rat enters the box, when it has broken an IR beam
# ## NOTE: Okay. Do we want to add one of these IR beams, or should we have some other mechanism to start the trials??
# ##       Possible solutions: Comp Vision. Button on box to press... I like comp vision it's simple.
```


