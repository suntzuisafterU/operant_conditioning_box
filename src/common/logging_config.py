"""
Global logging configuration module for RATS system.

This module provides a centralized logging system that can be configured
at startup and used throughout the application.
"""

import logging
import os
from typing import Optional

from common.constants import DEFAULT_LOG_PATH, DEFAULT_LOG_LEVEL

# Add custom TRACE logging level
TRACE_LEVEL = 5
logging.addLevelName(TRACE_LEVEL, "TRACE")

def trace(self, message, *args, **kwargs):
    """Log a message with severity 'TRACE'."""
    if self.isEnabledFor(TRACE_LEVEL):
        self._log(TRACE_LEVEL, message, args, **kwargs)

# Add the trace method to Logger class
logging.Logger.trace = trace


class GlobalLoggerConfig:
    """Singleton class to manage global logging configuration."""
    
    _instance: Optional['GlobalLoggerConfig'] = None
    _initialized = False
    
    def __new__(cls):
        if cls._instance is None:
            cls._instance = super().__new__(cls)
        return cls._instance
    
    def __init__(self):
        if not GlobalLoggerConfig._initialized:
            self.configure()
            self.formatter = logging.Formatter(
                '%(asctime)s - %(name)s - %(levelname)s - %(message)s'
            )
            GlobalLoggerConfig._initialized = True
    
    def configure(self, log_level: str = "INFO", log_file_path: str = DEFAULT_LOG_PATH):
        """Configure the global logging settings."""
        if log_level.upper() == "TRACE":
            numeric_level = TRACE_LEVEL
        else:
            numeric_level = getattr(logging, log_level.upper(), logging.INFO)
        
        self.log_level = numeric_level
        self.log_file_path = log_file_path
        
        # Create log directories if they don't exist
        os.makedirs(os.path.dirname(log_file_path) if os.path.dirname(log_file_path) else '.', exist_ok=True)
    
    def for_testing(self, log_file_path: str, log_level='TRACE') -> list[logging.FileHandler]:
        """
        Configure logging for testing with a single log file.
        
        This method:
        1. Clears/creates the log file
        2. Configures global logging to use TRACE level
        3. Sets up all available loggers to use the same log file and updates the global config.
        4. Removes existing handlers from loggers to avoid duplicate messages
        5. Returns handlers for cleanup in test teardown
        """
        # Clear/create the log file
        with open(log_file_path, 'w') as f:
            pass
        
        # Configure global settings (sets self.log_level and self.log_file_path)
        self.configure(log_level=log_level, log_file_path=log_file_path)
        
        # Create a single file handler that all loggers will share
        file_handler = logging.FileHandler(log_file_path)
        file_handler.setLevel(self.log_level)  # Use the configured log level
        file_handler.setFormatter(self.formatter)

        all_loggers = self.get_all_active_loggers()
        
        handlers = []
        
        # Configure each logger
        for _logger_name, logger in all_loggers.items():
            
            # Remove and close existing handlers to avoid duplicates
            for handler in logger.handlers[:]:
                logger.removeHandler(handler)
                handler.close()
            
            # Add the shared file handler
            logger.addHandler(file_handler)
            logger.setLevel(self.log_level)  # Use the configured log level
            logger.propagate = False
        
        handlers.append(file_handler)
        return handlers
    
    @staticmethod
    def get_all_active_loggers() -> dict[str, logging.Logger]:
        """
        Get all active loggers in the logging system.
        
        Returns:
            Dictionary mapping logger names to Logger objects. Includes the root logger
            with key 'root'. Only returns actual Logger instances, not PlaceHolder objects.
            
        Example:
            loggers = GlobalLoggerConfig.get_all_active_loggers()
            for name, logger in loggers.items():
                print(f"{name}: {len(logger.handlers)} handlers")
        """
        loggers = {'root': logging.getLogger()}
        
        # All other loggers are stored in Logger.manager.loggerDict
        for name, logger_obj in logging.Logger.manager.loggerDict.items():
            # Note: some entries might be PlaceHolder objects, not actual Loggers
            if isinstance(logger_obj, logging.Logger):
                loggers[name] = logger_obj
        
        return loggers
    
    @staticmethod
    def print_logger_status():
        """
        Print a summary of all active loggers and their handlers.
        
        Useful for debugging logger configuration issues.
        """
        loggers = GlobalLoggerConfig.get_all_active_loggers()
        print(f"\n{'='*70}")
        print(f"Active Loggers: {len(loggers)}")
        print(f"{'='*70}")
        
        for name, logger in sorted(loggers.items()):
            print(f"\nLogger: '{name}'")
            print(f"  Level: {logging.getLevelName(logger.level)}")
            print(f"  Propagate: {logger.propagate}")
            print(f"  Handlers: {len(logger.handlers)}")
            
            for i, handler in enumerate(logger.handlers, 1):
                handler_type = type(handler).__name__
                level = logging.getLevelName(handler.level)
                
                if isinstance(handler, logging.FileHandler):
                    print(f"    [{i}] {handler_type} -> {handler.baseFilename} (level: {level})")
                elif isinstance(handler, logging.StreamHandler):
                    print(f"    [{i}] {handler_type} (level: {level})")
                else:
                    print(f"    [{i}] {handler_type} (level: {level})")
        
        print(f"\n{'='*70}\n")


def get_logger(name: str) -> logging.Logger:
    """
    Get a logger with the specified name using global configuration.
    
    Args:
        name: The name for the logger (typically __name__)
        
    Returns:
        Configured logger instance
    """
    config = GlobalLoggerConfig()
    logger = logging.getLogger(name)
    
    # Only configure if the logger doesn't already have handlers
    if not logger.handlers:
        # When launched by the Go runner (RATS_LOG_PATH set), Go is already
        # capturing this process's stdout/stderr into the canonical log file
        # via dup2. Adding a FileHandler here would double every log line
        # (once via StreamHandler -> stdout -> Go's fd, once via FileHandler)
        # and the FileHandler's mode='w' would truncate any bytes Go has
        # already captured. Skip it; the StreamHandler below is sufficient.
        if not os.environ.get("RATS_LOG_PATH"):
            file_handler = logging.FileHandler(config.log_file_path, mode='w')
            file_handler.setFormatter(config.formatter)
            file_handler.setLevel(config.log_level)
            logger.addHandler(file_handler)

        # Create console handler
        console_handler = logging.StreamHandler()
        console_handler.setFormatter(config.formatter)
        console_handler.setLevel(config.log_level)

        logger.addHandler(console_handler)
        logger.setLevel(config.log_level)

        # Prevent log messages from being duplicated in parent loggers
        logger.propagate = False
    
    return logger


def get_event_logger() -> logging.Logger:
    """
    Get the special event logger for hardware events.
    
    Returns:
        Configured event logger instance
    """
    return get_logger("events")

def configure_global_logging(log_level: str = DEFAULT_LOG_LEVEL, log_file_path: str = DEFAULT_LOG_PATH):
    """
    Configure the global logging system.
    
    This should be called once at application startup.
    
    Args:
        log_level: Log level as string (TRACE, DEBUG, INFO, WARNING, ERROR, CRITICAL)
                Currently enforced to be TRACE for testing purposes.
        log_file_path: Path to the main log file
    """
    config = GlobalLoggerConfig()
    config.configure(log_level, log_file_path)
