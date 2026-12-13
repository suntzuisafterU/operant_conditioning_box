"""
Configuration management for RATS system.

This module handles reading and parsing configuration files for the RATS system.
"""

import configparser
import os
from typing import Dict, Any
from common.constants import DEFAULT_LOG_PATH, DEFAULT_CONFIG_PATH, DEFAULT_LOG_LEVEL


def init_whole_system():
    """ Call before importing anything else. """
    raise NotImplementedError('Why did I think we needed this? To init global options read from the ini file?')


class ConfigManager:
    """Manages configuration loading and access."""
    
    def __init__(self, config_file_path: str = DEFAULT_CONFIG_PATH):
        self.config_file_path = config_file_path
        self._config = configparser.ConfigParser()
        self._load_config()
    
    def _load_config(self):
        """Load configuration from file."""
        if os.path.exists(self.config_file_path):
            try:
                self._config.read(self.config_file_path)
            except (configparser.Error, IOError) as e:
                print(f"Warning: Failed to load config file {self.config_file_path}: {e}")
                print("Using default configuration.")
                self._setup_default_config()
        else:
            print(f"Config file {self.config_file_path} not found. Creating default config.")
            self._setup_default_config()
            self._save_default_config()
    
    def _setup_default_config(self):
        """Setup the default configuration."""
        # Clear any existing config
        self._config.clear()
        
        # Add logging section
        self._config.add_section('logging')
        self._config.set('logging', 'log_level', DEFAULT_LOG_LEVEL)  # Available levels: TRACE, DEBUG, INFO, WARNING, ERROR, CRITICAL
        self._config.set('logging', 'log_file_path', DEFAULT_LOG_PATH)
    
    def _save_default_config(self):
        """Save the default configuration to file."""
        try:
            # Create directories if they don't exist
            os.makedirs(os.path.dirname(self.config_file_path) if os.path.dirname(self.config_file_path) else '.', exist_ok=True)
            
            with open(self.config_file_path, 'w') as f:
                self._config.write(f)
            print(f"Default configuration saved to {self.config_file_path}")
        except IOError as e:
            print(f"Warning: Failed to save default config: {e}")
    
    def get(self, key_path: str, default: Any = None) -> Any:
        """
        Get a configuration value using dot notation.
        
        Args:
            key_path: Dot-separated path to the config value (e.g., "logging.log_level")
            default: Default value if key is not found
            
        Returns:
            Configuration value or default
        """
        if '.' not in key_path:
            return default
        
        section, key = key_path.split('.', 1)
        
        try:
            if self._config.has_section(section) and self._config.has_option(section, key):
                value = self._config.get(section, key)
                # Try to convert to appropriate type
                return self._convert_value(value)
            else:
                return default
        except (configparser.Error, ValueError):
            return default
    
    def _convert_value(self, value: str) -> Any:
        """Convert string value to appropriate Python type."""
        # Try to convert to int
        try:
            return int(value)
        except ValueError:
            pass
        
        # Try to convert to float
        try:
            return float(value)
        except ValueError:
            pass
        
        # Try to convert to boolean
        if value.lower() in ('true', 'false'):
            return value.lower() == 'true'
        
        # Return as string
        return value
    
    def get_logging_config(self) -> Dict[str, Any]:
        """Get the logging configuration section."""
        if not self._config.has_section('logging'):
            return {}
        return dict(self._config.items('logging'))
